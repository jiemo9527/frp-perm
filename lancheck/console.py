"""Isolated management API smoke test; no production credentials or external services."""
import contextlib, hashlib, io, json, socket, socketserver, subprocess, sys, tempfile, threading, urllib.request, zipfile
from pathlib import Path
from e2e import free, echo
from runtime import ResetAwareEcho, wait

PROGRAMS = {
    'Windows': {'Windows/frpc.exe'},
    'Linux': {f'Linux/{a}/frpc' for a in ('x64','arm64','armv7')},
    'macOS': {f'macOS/{a}/frpc' for a in ('x64','arm64')},
    'Android': {'Android/FRP-WADB.apk','Android/Shizuku-Next.apk','Android/Shizuku-Next-LICENSE.txt'},
}

def test(server, client):
    with tempfile.TemporaryDirectory() as folder, contextlib.ExitStack() as stack:
        root=Path(folder); admin,hub=free(),free()
        opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
        def spawn(cwd,*args):
            proc=subprocess.Popen(args,cwd=cwd,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
            def stop():
                if proc.poll() is None: proc.terminate();proc.wait(8)
            stack.callback(stop)
        def api(path,**body):
            headers={'Content-Type':'application/json','Authorization':'Bearer '+(root/'admin.key').read_text().strip()}
            req=urllib.request.Request(f'http://127.0.0.1:{admin}/api/{path}',json.dumps(body).encode() if body else None,headers)
            with opener.open(req,timeout=30) as res:return res.read()
        def edit(op,**fields):api('edit',Op=op,**fields)
        def devices():return {d['ID']:d for d in json.loads(api('state'))['Devices']}
        def pc():return devices()['pc']
        def install(id):
            with zipfile.ZipFile(io.BytesIO(api('profile',ID=id))) as z:z.extractall(root/id)
            spawn(root/id,client,'-c','frpc.toml')
        spawn(root,server,'-admin',f'127.0.0.1:{admin}','-port',str(hub),'-data',folder)
        wait(lambda:api('state'),'startup')
        for platform,files in PROGRAMS.items():
            with zipfile.ZipFile(io.BytesIO(api('program',Platform=platform))) as z:
                assert set(z.namelist())==files|{'LICENSE.txt','SHA256SUMS.txt'}
                lines=z.read('SHA256SUMS.txt').decode().splitlines()
                assert set(lines)=={hashlib.sha256(z.read(n)).hexdigest()+'  '+n for n in files|{'LICENSE.txt'}}
                if platform=='Windows':assert z.read('Windows/frpc.exe')==client.read_bytes()
        print('Program-only ZIP and checksum: Windows, Linux, macOS, Android')
        srv=stack.enter_context(socketserver.ThreadingTCPServer(('127.0.0.1',0),ResetAwareEcho));srv.daemon_threads=True
        threading.Thread(target=srv.serve_forever,daemon=True).start();stack.callback(srv.shutdown)
        edit('pool',Pool='127.20.9.0/24',MinPort=23400,MaxPort=23899)
        edit('add',ID='home',LAN=True);edit('add',ID='pc');edit('organize',ID='pc',Group='tests',Favorite=True)
        for selected in (['Android'], ['Windows', 'Android'], ['Windows']):
            with zipfile.ZipFile(io.BytesIO(api('bundle',ID='pc',Platforms=selected))) as z:
                assert z.namelist()[:4]==['frpc.toml','ca.crt','client.crt','client.key']
                expected=PROGRAMS['Android'] if 'Android' in selected else set()
                assert {n for n in z.namelist() if n.startswith('Android/')}==expected, selected
                sums=z.read('SHA256SUMS.txt').decode().splitlines()
                assert {s for s in sums if '  Android/' in s}=={hashlib.sha256(z.read(n)).hexdigest()+'  '+n for n in expected}
                if expected:
                    assert 'Shizuku-Next.apk' in z.read('使用说明.txt').decode('utf-8-sig')
        print('Android companion APK, platform selection and checksums OK')
        for name in ('one','two'):edit('service',ID='pc',Service=name,Port=srv.server_address[1],Protocol='tcp')
        first=pc();host=first['Loopback'];assert first['Group']=='tests' and first['Favorite'] and host.startswith('127.20.9.')
        ports={s['Name']:s['Bind'] for s in first['Services']};a,b=ports['one'],ports['two'];assert 23400<=a<=23899 and 23400<=b<=23899 and a!=b
        install('pc');install('home');wait(lambda:echo(a,host) and echo(b,host),'independent IP')
        with socket.create_connection((host,b),timeout=4) as held:
            held.sendall(b'1');assert held.recv(1)==b'1'
            edit('pause',ID='pc',Service='one');wait(lambda:not echo(a,host),'pause')
            assert next(s for s in pc()['Services'] if s['Name']=='one')['Paused']
            held.sendall(b'2');assert held.recv(1)==b'2'
            edit('resume',ID='pc',Service='one');wait(lambda:echo(a,host),'resume')
        print('Pause and resume preserved ports and other live service')
        edit('address',ID='pc',Loopback='');new=pc()['Loopback'];assert new!=host and new.startswith('127.20.9.')
        wait(lambda:echo(a,new) and echo(b,new) and not echo(a,host),'address moved')
        wait(lambda:all(d['Info']['Sync']=='synced' for d in devices().values()),'ACK')
        probe=json.loads(api('probe',ID='pc',Service='one',From='home'));assert probe['TCP']=='ok',probe
        print('On-demand probe and independent IP reassignment OK')
        # Chinese service names work end to end. Change roles while a service is published and in use.
        edit('service',ID='home',Service='http-卡券',Port=srv.server_address[1],Protocol='tcp')
        own=devices()['home']['Services'][0];wait(lambda:devices()['home']['Services'][0]['Status']=='ok','manager publishes')
        with socket.create_connection((new,a),timeout=4) as held:
            held.sendall(b'1');assert held.recv(1)==b'1';assert not echo(own['Bind'],own['Loopback'])
            since=pc()['Info']['Since'];edit('promote',ID='pc');wait(lambda:echo(own['Bind'],own['Loopback']),'promoted device reaches the manager')
            held.sendall(b'2');assert held.recv(1)==b'2'
            assert any(c['Target']=='pc.one' for c in devices()['home']['Info']['Connections'])
            with socket.create_connection((own['Loopback'],own['Bind']),timeout=4) as gone:
                gone.sendall(b'3');assert gone.recv(1)==b'3'
                edit('demote',ID='pc')
                try:assert not gone.recv(1)
                except ConnectionResetError:pass
            wait(lambda:not echo(own['Bind'],own['Loopback']),'demoted device loses access')
            assert json.loads(api('probe',ID='pc',Service='one',From='home'))['TCP']=='ok'
            held.sendall(b'4');assert held.recv(1)==b'4' and pc()['Info']['Since']==since and echo(b,new)
        print('Promote and demote live: services, address, session and open connection kept')
        entries=json.loads(api('history'));assert any('暂停' in e['Detail'] for e in entries) and any('恢复' in e['Detail'] for e in entries)
        assert any(e['Up'] or e['Down'] for e in entries if 'Up' in e and 'Down' in e)
        print('Audit and connection events OK')

if __name__=='__main__':test(*[Path(s).resolve() for s in sys.argv[1:]])
