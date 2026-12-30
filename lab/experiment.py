#!/usr/bin/env python3
"""Bounded OVS zone admission comparison; disposable VM only."""
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import time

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

def scenario(binpath, offset, adaptive, directory):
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
                run("ovs-ofctl","add-flow",br,f"priority=100,in_port={src},udp,actions=ct(commit,zone={z}),output:{dst}")
            app("dpctl/ct-set-limits","system@ovs-system",f"zone={z},limit=20")
            limits.append(z)
            server="import socket;s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.bind(('10.77.0.2',9000))\nwhile True:\n d,a=s.recvfrom(1024);s.sendto(d,a)"
            processes.append(subprocess.Popen(["ip","netns","exec",s,"python3","-c",server]))
        time.sleep(1)
        clients=[f"og{offset}c{i}" for i in range(4)]
        warm=[exchange(ns,10000,n) for ns,n in zip(clients,[18,2,2,2])]
        if warm!=[18,2,2,2]:
            raise RuntimeError(f"baseline warmup failed: {warm}")
        p=pathlib.Path(directory)/f"policy-{offset}.json"
        p.write_text(json.dumps({"capacity":100,"reserve":20,"tenants":[
            {"ID":"alpha","Zones":zones[:2],"Budget":40},
            {"ID":"beta","Zones":[zones[2]],"Budget":20},
            {"ID":"gamma","Zones":[zones[3]],"Budget":20}]}))
        plan=None
        if adaptive:
            before=app("dpctl/ct-get-limits","system@ovs-system")
            preview=json.loads(run(binpath,"-mode","plan","-adaptive","-config",str(p)))
            if before!=app("dpctl/ct-get-limits","system@ovs-system"):
                raise RuntimeError("dry-run changed the snapshot")
            plan=json.loads(run(binpath,"-mode","apply","-adaptive","-config",str(p),
                "-allow-lab-write","-journal",str(pathlib.Path(directory)/f"journal-{offset}.json")))
            if preview!=plan:
                raise RuntimeError("dry-run and apply plan differed")
        hot=exchange(clients[0],11000,10)
        healthy=[exchange(ns,11000,4) for ns in clients[2:]]
        sample=app("dpctl/ct-get-limits","system@ovs-system")
        return {"adaptive":adaptive,"warmup_success":warm,"hot_success":hot,
                "hot_attempts":10,"healthy_success":healthy,"healthy_attempts_each":4,
                "zone_snapshot":sample,"plan":plan}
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
        print(json.dumps({"kernel":run("uname","-r"),"ovs":run("ovs-vsctl","--version"),
                          "trials":trials},indent=2))

if __name__=="__main__":
    main()
