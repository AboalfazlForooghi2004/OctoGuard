#!/usr/bin/env python3
"""Actual non-OVS TCP pressure in a disposable *nested* guest, never a runner."""
import json
import os
import pathlib
import selectors
import signal
import socket
import subprocess
import sys
import threading
import time

MAX = pathlib.Path("/proc/sys/net/netfilter/nf_conntrack_max")
COUNT = pathlib.Path("/proc/sys/net/netfilter/nf_conntrack_count")
JOURNAL = pathlib.Path("/var/lib/octoguard-lab/transaction.json")
NS = "og-pressure"
IFACE = "og-press-host"
BR = "og-pressure-br"
ZONE = "101"

def run(*args):
    return subprocess.check_output(args, text=True, timeout=30).strip()

def cleanup(*args):
    subprocess.run(args, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=20)

def count():
    return int(COUNT.read_text())

def set_max(value):
    MAX.write_text(str(value))

def server(listener, stop):
    sel = selectors.DefaultSelector()
    sel.register(listener, selectors.EVENT_READ)
    clients = []
    try:
        while not stop.is_set():
            for key, _ in sel.select(.1):
                if key.fileobj is listener:
                    s, _ = listener.accept()
                    s.setblocking(False)
                    clients.append(s)
                    sel.register(s, selectors.EVENT_READ)
                else:
                    s = key.fileobj
                    try:
                        data = s.recv(64)
                        if data:
                            s.sendall(data)
                        else:
                            sel.unregister(s)
                            s.close()
                    except OSError:
                        try:
                            sel.unregister(s)
                        except Exception:
                            pass
                        s.close()
    finally:
        sel.close()
        for s in clients:
            s.close()

CLIENT = """
import json, socket, sys
clients=[]
for i in range(320):
    s=socket.socket()
    s.settimeout(.20)
    try:
        s.connect(('198.18.91.1',19091))
        s.sendall(b'x')
        if s.recv(1)!=b'x': raise OSError('echo mismatch')
        clients.append(s)
    except OSError:
        s.close()
print(json.dumps({'attempted':320,'admitted':len(clients)}),flush=True)
for _ in sys.stdin:
    clients[0].sendall(b'y')
    print('ok' if clients[0].recv(1)==b'y' else 'fail',flush=True)
"""

def main():
    marker = pathlib.Path("/run/octoguard-isolated-pressure-vm")
    if (os.geteuid()!=0 or os.environ.get("OCTOGUARD_ISOLATED_PRESSURE_VM")!="1"
            or not marker.is_file() or marker.stat().st_uid!=0
            or marker.read_text().strip()!="disposable-nested-guest"):
        raise SystemExit("refusing global pressure outside provisioned nested guest")
    if run("systemd-detect-virt") not in ("kvm","qemu"):
        raise SystemExit("requires independent QEMU/KVM guest")
    binary = str(pathlib.Path(sys.argv[1]).resolve())
    original = int(MAX.read_text())
    if original < 1024 or count() > 48:
        raise SystemExit("unexpected baseline; no global sysctl change")
    if run("ovs-vsctl","list-br") or JOURNAL.parent.exists():
        raise SystemExit("requires fresh standalone guest")
    stop = threading.Event()
    listener = None
    thread = None
    proc = None
    touched = False
    def interrupted(signum, frame):
        raise InterruptedError("pressure test interrupted")
    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    try:
        run("ovs-vsctl","add-br",BR)
        run("ovs-appctl","dpctl/ct-set-limits","system@ovs-system",f"zone={ZONE},limit=20")
        JOURNAL.parent.mkdir(mode=0o700)
        policy = JOURNAL.parent/"pressure-policy.json"
        policy.write_text(json.dumps({"capacity":128,"reserve":64,"tenants":[
            {"ID":"lab","Zones":[101],"Budget":40}]}))
        run(binary,"-mode","plan","-config",str(policy))
        # Non-OVS path: a veth into the guest's initial network namespace.
        run("ip","netns","add",NS)
        run("ip","link","add",IFACE,"type","veth","peer","name","eth0","netns",NS)
        run("ip","addr","add","198.18.91.1/24","dev",IFACE)
        run("ip","link","set",IFACE,"up")
        run("ip","-n",NS,"addr","add","198.18.91.2/24","dev","eth0")
        run("ip","-n",NS,"link","set","eth0","up")
        run("nft","add","table","inet","ogpressure")
        run("nft","add","chain","inet","ogpressure","input",
            "{ type filter hook input priority filter; policy accept; }")
        run("nft","add","rule","inet","ogpressure","input","iifname",IFACE,
            "ct","state","new,established","counter")
        listener = socket.socket()
        listener.bind(("198.18.91.1",19091))
        listener.listen(128)
        thread = threading.Thread(target=server,args=(listener,stop),daemon=True)
        thread.start()
        baseline = count()
        if baseline > 48:
            raise RuntimeError("baseline changed before saturation")
        touched = True
        set_max(256)
        if int(MAX.read_text()) != 256:
            raise RuntimeError("kernel did not accept isolated limit")
        proc = subprocess.Popen(["ip","netns","exec",NS,"python3","-c",CLIENT],
                                stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True)
        # The child has bounded socket attempts; use an explicit read deadline.
        sel = selectors.DefaultSelector()
        sel.register(proc.stdout,selectors.EVENT_READ)
        if not sel.select(100):
            raise RuntimeError("traffic generator timeout")
        result = json.loads(proc.stdout.readline())
        observed = count()
        result.update(kernel_baseline=baseline,kernel_count=observed,kernel_max=256)
        print(json.dumps(result),flush=True)
        if observed < 256 or result["admitted"] >= result["attempted"]:
            raise RuntimeError("global saturation and real admission refusal not established")
        before = run("ovs-appctl","dpctl/ct-get-limits","system@ovs-system")
        denial = subprocess.run([binary,"-mode","apply","-config",str(policy),
                                "-allow-lab-write"],capture_output=True,text=True,timeout=35)
        if denial.returncode==0 or "kernel conntrack headroom exhausted" not in denial.stderr:
            raise RuntimeError("guard did not specifically deny exhausted kernel headroom: "+denial.stderr)
        if before != run("ovs-appctl","dpctl/ct-get-limits","system@ovs-system") or JOURNAL.exists():
            raise RuntimeError("refused apply changed zone limits or created a journal")
        proc.stdin.write("ping\n"); proc.stdin.flush()
        if not sel.select(5) or proc.stdout.readline().strip()!="ok":
            raise RuntimeError("established TCP failed during pressure")
        set_max(original)
        run(binary,"-mode","apply","-config",str(policy),"-allow-lab-write")
        after = json.loads(run(binary,"-mode","inspect"))
        if after["Zones"]["101"]["Limit"] != 40:
            raise RuntimeError("safe post-pressure apply did not converge")
        print(json.dumps({"global_saturation":True,"guard_denied_without_write":True,
                          "established_tcp_survived":True,"post_pressure_apply":True,
                          "restored_kernel_max":int(MAX.read_text())}),flush=True)
    finally:
        if touched:
            set_max(original)
        if proc is not None:
            proc.terminate()
            try: proc.wait(timeout=5)
            except subprocess.TimeoutExpired: proc.kill(); proc.wait()
        stop.set()
        if thread is not None: thread.join(timeout=2)
        if listener is not None: listener.close()
        cleanup("nft","delete","table","inet","ogpressure")
        cleanup("ip","netns","del",NS)
        cleanup("ovs-appctl","dpctl/ct-del-limits","system@ovs-system","zone=101")
        cleanup("ovs-vsctl","--if-exists","del-br",BR)

if __name__=="__main__":
    main()
