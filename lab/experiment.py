#!/usr/bin/env python3
"""Bounded OVS zone admission comparison; disposable VM only."""
import json
import os
import pathlib
import subprocess
import sys
import shutil
import signal
import shlex
import select
from concurrent.futures import ThreadPoolExecutor
import tempfile
import time

JOURNAL = pathlib.Path("/var/lib/octoguard-lab/transaction.json")

def run(*args):
    return subprocess.check_output(args, text=True).strip()

def app(*args):
    return run("ovs-appctl", *args)

def exchange(ns, start, count):
    code = """import socket,sys
ok=0
for port in range(int(sys.argv[1]),int(sys.argv[1])+int(sys.argv[2])):
    with socket.socket(socket.AF_INET,socket.SOCK_DGRAM) as s:
        s.settimeout(.18)
        s.bind(('10.77.0.1',port))
        try:
            s.sendto(b'guard',('10.77.0.2',9000))
            ok+=s.recv(32)==b'guard'
        except TimeoutError:
            pass
print(ok)
"""
    return int(run("ip","netns","exec",ns,"python3","-c",code,str(start),str(count)))

def crash_recovery(binpath, policy, preview, directory):
    """Kill the actual CLI after its first acknowledged OVS mutation."""
    if not preview["changes"]:
        raise RuntimeError("crash test requires a nonempty change plan")
    shimdir = pathlib.Path(directory) / "shim"
    shimdir.mkdir(mode=0o700)
    real = shutil.which("ovs-appctl")
    if not real:
        raise RuntimeError("missing ovs-appctl")
    shim = shimdir / "ovs-appctl"
    shim.write_text("#!/bin/sh\n" + shlex.quote(real) + ' "$@"\n'
                    'rc=$?\n'
                    'if [ "$rc" -eq 0 ] && [ "$1" = "dpctl/ct-set-limits" ]; then\n'
                    '    kill -KILL "$PPID"\n'
                    'fi\nexit "$rc"\n')
    shim.chmod(0o700)
    journal = JOURNAL
    env = dict(os.environ, PATH=str(shimdir) + os.pathsep + os.environ["PATH"])
    result = subprocess.run([binpath, "-mode", "apply", "-adaptive", "-config", str(policy),
                             "-allow-lab-write", "-journal", str(journal)],
                            env=env, capture_output=True, text=True, timeout=40)
    if result.returncode != -signal.SIGKILL:
        raise RuntimeError(f"expected SIGKILL, got {result.returncode}: {result.stderr}")
    pending = json.loads(journal.read_text())
    if pending["state"] != "pending":
        raise RuntimeError("missing durable pending transaction")
    intermediate = json.loads(run(binpath, "-mode", "inspect"))
    first = preview["changes"][0]
    if intermediate["Zones"][str(first["zone"])]["Limit"] != first["after"]:
        raise RuntimeError("first real OVS write did not take effect")
    denied = subprocess.run([binpath,"-mode","apply","-adaptive","-config",str(policy),
                             "-allow-lab-write"],capture_output=True,text=True,timeout=40)
    if denied.returncode == 0 or "pending transaction blocks" not in denied.stderr:
        raise RuntimeError("pending journal did not block a second apply")
    run(binpath, "-mode", "recover", "-allow-lab-write", "-journal", str(journal))
    recovered = json.loads(run(binpath, "-mode", "inspect"))
    if recovered["Default"] != pending["baseline"]["Default"] or {
        k: v["Limit"] for k, v in recovered["Zones"].items()
    } != {k: v["Limit"] for k, v in pending["baseline"]["Zones"].items()}:
        raise RuntimeError("recovery did not restore the full baseline")
    if json.loads(journal.read_text())["state"] != "rolled_back":
        raise RuntimeError("recovery was not durably finalized")
    return {"sigkill": True, "first_write_observed": True, "baseline_restored": True, "ovn_marker_write_denied": True, "pending_apply_denied": True, "shadow_read_only": True}


def tcp_ping(client):
    client.stdin.write("ping\n")
    client.stdin.flush()
    ready, _, _ = select.select([client.stdout], [], [], 5)
    if not ready or client.stdout.readline().strip() != "ok":
        raise RuntimeError("established TCP connection did not survive")


def scenario(binpath, offset, adaptive, directory, scale=1, soak_seconds=0):
    zones=[101+offset,102+offset,201+offset,301+offset]
    bridges=[]
    namespaces=[]
    links=[]
    processes=[]
    limits=[]
    try:
        for i,z in enumerate(zones):
            br=f"og{offset}b{i}"
            c=f"og{offset}c{i}"
            s=f"og{offset}s{i}"
            ci=f"og{offset}i{i}"
            si=f"og{offset}j{i}"
            run("ovs-vsctl","add-br",br)
            bridges.append(br)
            for ns,host,peer,addr in [(c,ci,"eth0","10.77.0.1/24"),(s,si,"eth0","10.77.0.2/24")]:
                run("ip","netns","add",ns)
                namespaces.append(ns)
                run("ip","link","add",host,"type","veth","peer","name",peer,"netns",ns)
                links.append(host)
                run("ip","link","set",host,"up")
                run("ip","-n",ns,"addr","add",addr,"dev",peer)
                run("ip","-n",ns,"link","set",peer,"up")
                run("ovs-vsctl","add-port",br,host)
            cp=run("ovs-vsctl","get","Interface",ci,"ofport")
            sp=run("ovs-vsctl","get","Interface",si,"ofport")
            run("ovs-ofctl","del-flows",br)
            run("ovs-ofctl","add-flow",br,"priority=10,arp,actions=NORMAL")
            for src,dst in [(cp,sp),(sp,cp)]:
                for transport in ("udp","tcp"):
                    run("ovs-ofctl","add-flow",br,f"priority=100,in_port={src},{transport},actions=ct(commit,zone={z}),output:{dst}")
            app("dpctl/ct-set-limits","system@ovs-system",f"zone={z},limit={20*scale}")
            limits.append(z)
            server="import socket;s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.bind(('10.77.0.2',9000))\nwhile True:\n d,a=s.recvfrom(1024);s.sendto(d,a)"
            processes.append(subprocess.Popen(["ip","netns","exec",s,"python3","-c",server]))
        time.sleep(1)
        clients=[f"og{offset}c{i}" for i in range(4)]
        tcp_server = """import socket
s=socket.socket();s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1)
s.bind(('10.77.0.2',9001));s.listen(1)
c,_=s.accept()
while True:
 d=c.recv(1024)
 if not d: break
 c.sendall(d)
"""
        processes.append(subprocess.Popen(["ip","netns","exec",f"og{offset}s1","python3","-c",tcp_server]))
        time.sleep(.3)
        tcp_client = """import socket,sys
s=socket.create_connection(('10.77.0.2',9001),5)
s.settimeout(5)
for _ in sys.stdin:
 s.sendall(b'ping')
 d=b''
 while len(d)<4:
  part=s.recv(4-len(d))
  if not part: raise RuntimeError('closed connection')
  d+=part
 print('ok' if d==b'ping' else 'bad',flush=True)
"""
        client=subprocess.Popen(["ip","netns","exec",clients[1],"python3","-c",tcp_client],
            stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True)
        processes.append(client)
        tcp_ping(client)
        warm=[exchange(ns,10000,n) for ns,n in zip(clients,[18*scale,2*scale,2*scale,2*scale])]
        if warm!=[18*scale,2*scale,2*scale,2*scale]:
            raise RuntimeError(f"baseline warmup failed: {warm}")
        p=pathlib.Path(directory)/f"policy-{offset}.json"
        p.write_text(json.dumps({"capacity":100*scale,"reserve":20*scale,"tenants":[
            {"ID":"alpha","Zones":zones[:2],"Budget":40*scale},
            {"ID":"beta","Zones":[zones[2]],"Budget":20*scale},
            {"ID":"gamma","Zones":[zones[3]],"Budget":20*scale}]}))
        plan=None
        crash=None
        if adaptive:
            before=app("dpctl/ct-get-limits","system@ovs-system")
            preview=json.loads(run(binpath,"-mode","plan","-adaptive","-config",str(p)))
            if offset == 1000:
                capabilities=json.loads(run(binpath,"-mode","capabilities"))
                if capabilities["read_backend"]!="standalone-ovs" or capabilities["lab_write"]["state"]!="eligible":
                    raise RuntimeError(f"standalone capability selection failed: {capabilities}")
                print("CAPABILITIES "+json.dumps(capabilities),file=sys.stderr)
                selected=json.loads(run(binpath,"-mode","auto-inspect"))
                if selected["backend"]!="standalone-ovs":
                    raise RuntimeError("automatic standalone backend selection failed")
                samples=run(binpath,"-mode","shadow","-adaptive","-config",str(p),"--samples","2","--interval","1s").splitlines()
                if len(samples)!=2 or any(json.loads(s).get("plan")!=preview for s in samples):
                    raise RuntimeError("shadow plan differs from dry-run")
                if before!=app("dpctl/ct-get-limits","system@ovs-system"):
                    raise RuntimeError("shadow changed the snapshot")
                # Known OVN marker must fail closed without changing any limit.
                run("ovs-vsctl", "set", "Open_vSwitch", ".", "external_ids:ovn-remote=tcp:127.0.0.1:6642")
                try:
                    denied=subprocess.run([binpath,"-mode","apply","-adaptive","-config",str(p),
                        "-allow-lab-write"],
                        capture_output=True,text=True,timeout=40)
                    blocked=json.loads(run(binpath,"-mode","capabilities"))
                    if blocked["ownership"]["kind"]!="ovn" or blocked["lab_write"]["state"]=="eligible":
                        raise RuntimeError("OVN marker did not block standalone compatibility")
                    if denied.returncode == 0 or "external orchestrator marker" not in denied.stderr:
                        raise RuntimeError(f"ownership guard did not refuse OVN: {denied.stderr}")
                    if before != app("dpctl/ct-get-limits","system@ovs-system"):
                        raise RuntimeError("refused operation changed limits")
                finally:
                    run("ovs-vsctl", "remove", "Open_vSwitch", ".", "external_ids", "ovn-remote")
            if before!=app("dpctl/ct-get-limits","system@ovs-system"):
                raise RuntimeError("dry-run changed the snapshot")
            if offset == 1000:
                crash = crash_recovery(binpath, p, preview, directory)
            plan=json.loads(run(binpath,"-mode","apply","-adaptive","-config",str(p),
                "-allow-lab-write"))
            if preview!=plan:
                raise RuntimeError("dry-run and apply plan differed")
        # A hot workload and both healthy tenants submit connections at the
        # same time. Each namespace has a bounded number of attempts.
        start=time.monotonic()
        with ThreadPoolExecutor(max_workers=3) as pool:
            hot_f=pool.submit(exchange,clients[0],11000,10*scale)
            healthy_f=[pool.submit(exchange,ns,11000,4*scale) for ns in clients[2:]]
            hot=hot_f.result()
            healthy=[f.result() for f in healthy_f]
        elapsed=time.monotonic()-start
        tcp_ping(client)
        sample=app("dpctl/ct-get-limits","system@ovs-system")
        soak=None
        if soak_seconds:
            deadline=time.monotonic()+soak_seconds
            started=time.monotonic()
            rounds=0
            hot_admitted=hot_attempted=healthy_admitted=healthy_attempted=0
            peak_kernel=0
            with ThreadPoolExecutor(max_workers=3) as pool:
                while time.monotonic()<deadline:
                    # Fresh hot source ports; healthy tenants continuously
                    # exchange traffic on their own small bounded flow set.
                    h=pool.submit(exchange,clients[0],12000+(rounds%5000)*10,10)
                    hs=[pool.submit(exchange,ns,10000,4) for ns in clients[2:]]
                    hot_admitted+=h.result()
                    hot_attempted+=10
                    healthy_admitted+=sum(f.result() for f in hs)
                    healthy_attempted+=8
                    tcp_ping(client)
                    peak_kernel=max(peak_kernel,int(pathlib.Path("/proc/sys/net/netfilter/nf_conntrack_count").read_text()))
                    rounds+=1
                    time.sleep(.25)
            soak={"elapsed_seconds":time.monotonic()-started,"rounds":rounds,
                  "hot_attempts":hot_attempted,"hot_admitted":hot_admitted,
                  "healthy_attempts":healthy_attempted,"healthy_admitted":healthy_admitted,
                  "established_tcp_checks":rounds,"kernel_conntrack_count_peak":peak_kernel}
            if healthy_admitted!=healthy_attempted or hot_admitted>=hot_attempted or rounds<4:
                raise RuntimeError(f"bounded soak acceptance failed: {soak}")
        return {"adaptive":adaptive,"warmup_success":warm,"hot_success":hot,
                "hot_attempts":10*scale,"healthy_success":healthy,"healthy_attempts_each":4*scale,
                "concurrent_request_seconds":elapsed,"soak":soak,
                "zone_snapshot":sample,"plan":plan,"crash_recovery":crash,"established_tcp_survived":True}
    finally:
        for proc in processes:
            proc.terminate()
            proc.wait()
        if limits:
            app("dpctl/ct-del-limits","system@ovs-system","zone="+",".join(map(str,limits)))
        for br in reversed(bridges):
            run("ovs-vsctl","--if-exists","del-br",br)
        for link in links:
            subprocess.run(["ip","link","del",link],check=False,stderr=subprocess.DEVNULL)
        for ns in namespaces:
            run("ip","netns","del",ns)

def main():
    if os.getuid()!=0 or os.environ.get("OCTOGUARD_DISPOSABLE_VM")!="1":
        raise SystemExit("requires root and explicit disposable VM acknowledgement")
    if len(sys.argv)!=2:
        raise SystemExit("provide compiled OctoGuard path")
    binpath=str(pathlib.Path(sys.argv[1]).resolve())
    run("ovs-vsctl","add-br","og-preflight")
    try:
        initial=app("dpctl/ct-get-limits","system@ovs-system")
    finally:
        run("ovs-vsctl","del-br","og-preflight")
    if any(line.startswith("zone=") for line in initial.splitlines()):
        raise SystemExit("refusing existing explicit zone limits")
    JOURNAL.parent.mkdir(mode=0o700)  # refuse pre-existing state, even in disposable VM
    with tempfile.TemporaryDirectory() as tmp:
        trials=[]
        for i in range(10):
            # Separate zone IDs avoid reusing retained CT entries.
            static=scenario(binpath,i*2000,False,tmp)
            adaptive=scenario(binpath,i*2000+1000,True,tmp)
            trials.append({"trial":i+1,"static":static,"adaptive":adaptive})
            if static["hot_success"]!=2 or adaptive["hot_success"]!=10:
                raise SystemExit(f"unexpected admission outcome in trial {i+1}")
            if static["healthy_success"]!=[4,4] or adaptive["healthy_success"]!=[4,4]:
                raise SystemExit(f"healthy tenant check failed in trial {i+1}")
        stress_static=scenario(binpath,20000,False,tmp,scale=10)
        soak_seconds=int(os.environ.get("OCTOGUARD_SOAK_SECONDS","0"))
        if soak_seconds!=0 and not 30<=soak_seconds<=1800:
            raise SystemExit("soak duration must be 30..1800 seconds, or 0")
        stress_adaptive=scenario(binpath,21000,True,tmp,scale=10,soak_seconds=soak_seconds)
        if stress_static["hot_success"]!=20 or stress_adaptive["hot_success"]!=100:
            raise SystemExit("unexpected scaled admission outcome")
        if any(s["healthy_success"]!=[40,40] for s in (stress_static,stress_adaptive)):
            raise SystemExit("scaled healthy tenant check failed")
        print(json.dumps({"kernel":run("uname","-r"),"ovs":run("ovs-vsctl","--version"),
                          "trials":trials,"stress":{"static":stress_static,"adaptive":stress_adaptive}},indent=2))
    shutil.rmtree(JOURNAL.parent)  # only the directory created by this successful lab

if __name__=="__main__":
    main()
