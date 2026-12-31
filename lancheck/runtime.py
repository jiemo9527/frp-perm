"""End-to-end managed status, local port conflict, recovery and identity rotation."""
import contextlib, io, json, socket, socketserver, subprocess, sys, tempfile, threading, time, urllib.request, zipfile
from pathlib import Path
from e2e import free, Echo, echo

def wait(test,why,seconds=25):
    end=time.monotonic()+seconds
    while time.monotonic()<end:
        try:
            if test():return
        except (OSError,StopIteration):pass
        time.sleep(.25)
    raise AssertionError(why)

class ResetAwareEcho(Echo):
    def handle(self):
        try:super().handle()
        except ConnectionResetError:pass  # expected when the administrator kicks an active peer

def test(server,client):
    with tempfile.TemporaryDirectory() as folder, contextlib.ExitStack() as stack:
        root=Path(folder);admin,hub,bind,local=[free() for _ in range(4)]
        opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
        def spawn(cwd,*args):
            child=subprocess.Popen(args,cwd=cwd,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
            def cleanup():
                if child.poll() is None:child.terminate();child.wait(10)
            stack.callback(cleanup);return child
        def api(endpoint,**params):
            headers={'Content-Type':'application/json','Authorization':'Bearer '+(root/'admin.key').read_text().strip()}
            req=urllib.request.Request(f'http://127.0.0.1:{admin}/api/'+endpoint,json.dumps(params).encode() if params else None,headers)
            with opener.open(req,timeout=6) as res:return res.read()
        def device(name):return next(d for d in json.loads(api('state'))['Devices'] if d['ID']==name)
        def info(name):return device(name)['Info']
        def status():return device('phone')['Services'][0]['Status']
        def install(name,sub):
            with zipfile.ZipFile(io.BytesIO(api('profile',ID=name))) as z:
                assert z.namelist()==['frpc.toml','ca.crt','client.crt','client.key'];z.extractall(root/sub)
            return spawn(root/sub,client,'-c','frpc.toml')
        spawn(root,server,'-admin',f'127.0.0.1:{admin}','-port',str(hub),'-data',folder)
        wait(lambda:api('state'),'server startup')
        for name in ['home','phone']:api('edit',Op='add',ID=name,LAN=name=='home')
        access=device('phone')['Loopback'];block=stack.enter_context(socket.socket());block.bind((access,bind));block.listen()
        api('edit',Op='service',ID='phone',Service='app',Port=local,Bind=bind,Protocol='tcp+udp')
        phone=install('phone','phone');home=install('home','home')
        wait(lambda:info('phone')['Sync']=='synced' and status()=='unreachable','unreachable TCP target')
        assert device('phone')['Services'][0]['Channels']['app.udp']=='registered'
        wait(lambda:info('home')['Visits'] and info('home')['Visits'].get('phone.app')=='bind_failed','bind error not visible')
        assert info('home')['Sync']=='failed' and info('home')['Error'] and info('phone')['Expires']>time.time()
        print('ACK, unreachable TCP, UDP registration, bind conflict OK',flush=True)
        block.close();srv=stack.enter_context(socketserver.ThreadingTCPServer(('127.0.0.1',local),ResetAwareEcho));srv.daemon_threads=True
        threading.Thread(target=srv.serve_forever,daemon=True).start();stack.callback(srv.shutdown)
        wait(lambda:info('home')['Sync']=='synced' and status()=='ok' and echo(bind,access),'recovery without restart',45)
        assert info('home')['Revision']==info('home')['Ack'] and info('home')['IP']=='127.0.0.1'
        clone=install('home','copy');wait(lambda:info('home')['DuplicateAt']>0,'duplicate not recorded',45);assert clone.wait(10)!=0 and home.poll() is None and echo(bind,access)
        print('automatic retry, live recovery, duplicate refused OK',flush=True)
        with socket.create_connection((access,bind),timeout=5) as conn:
            conn.sendall(b'x'*4096)
            with conn.makefile('rb') as response:assert response.read(4096)==b'x'*4096
            wait(lambda:info('home')['Active']>=1 and info('phone')['TotalDown']>=4096 and info('home')['TodayUp']>=4096,'traffic')
            assert any(v['Target']=='phone.app' for v in info('home')['Connections'])
            api('edit',Op='kick',ID='phone');wait(lambda:info('phone')['Reason']=='管理员断开','kick missing')
            try:assert not conn.recv(1)
            except ConnectionResetError:pass
        if phone.poll() is None:phone.terminate();phone.wait(10)
        wait(lambda:not device('phone')['Online'],'disconnect')
        api('edit',Op='resetidentity',ID='phone');assert device('phone')['Services'][0]['Bind']==bind
        old=spawn(root/'phone',client,'-c','frpc.toml');assert old.wait(12)!=0
        install('phone','fresh');wait(lambda:status()=='ok' and echo(bind,access),'reissued profile')
        print('traffic, active streams, kick, revoked identity denied, reissue restored OK')
if __name__=='__main__':test(*[str(Path(v).resolve()) for v in sys.argv[1:]])