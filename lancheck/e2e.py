"""Real loopback-only FRP test. Requires lanfrps and frpc paths."""
import contextlib,io,json,os,pathlib,socket,socketserver,subprocess,sys,tempfile,threading,time,urllib.request,urllib.error,zipfile
from pathlib import Path

def free():
    with socket.socket() as s:
        s.bind(('127.0.0.1',0));return s.getsockname()[1]
class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while data:=self.request.recv(4096): self.request.sendall(data)

def retry(fn):
    deadline=time.monotonic()+12
    while time.monotonic()<deadline:
        try:
            if fn():return
        except OSError: pass
        time.sleep(.15)
    raise AssertionError('condition not reached: '+str(fn))
def echo(port,host='127.0.0.1'):
    try:
        with socket.create_connection((host,port),timeout=1.5) as c:
            c.sendall(b'check');return c.recv(5)==b'check'
    except OSError:return False

def main(server,client):
    with tempfile.TemporaryDirectory() as d,contextlib.ExitStack() as scope:
        root=Path(d); admin,hub,a,b,extra=[free() for _ in range(5)]
        service=scope.enter_context(socketserver.ThreadingTCPServer(('127.0.0.1',0),Echo));service.daemon_threads=True
        threading.Thread(target=service.serve_forever,daemon=True).start();scope.callback(service.shutdown)
        def spawn(cwd,*cmd):
            out=scope.enter_context(open(cwd/'run.log','ab'));p=subprocess.Popen(cmd,cwd=cwd,stdout=out,stderr=subprocess.STDOUT)
            def stop():
                if p.poll() is None:p.terminate();p.wait(8)
            scope.callback(stop);return p
        p=spawn(root,server,'-admin',f'127.0.0.1:{admin}','-port',str(hub),'-data',d)
        url=f'http://127.0.0.1:{admin}'
        def request(path,auth=True,**data):
            headers={'Content-Type':'application/json'}
            if auth:headers['Authorization']='Bearer '+(root/'admin.key').read_text().strip()
            req=urllib.request.Request(url+path,json.dumps(data).encode() if data else None,headers)
            with urllib.request.urlopen(req,timeout=3) as r:return r.read()
        def edit(op,**data):return request('/api/edit',Op=op,**data)
        retry(lambda:p.poll()!=None or request('/api/state'))
        assert p.poll() is None, 'server not running: '+(root/'run.log').read_text()[-400:]
        try: request('/api/state',False);raise AssertionError('unauthenticated management')
        except urllib.error.HTTPError as ex:assert ex.code==401
        for id,port in [('pc',a),('phone',b)]:
            edit('add',ID=id);edit('service',ID=id,Service='echo',Port=service.server_address[1],Bind=port)
        edit('service',ID='pc',Service='other',Port=service.server_address[1],Bind=extra)
        import ssl,http.server,http.client,tomllib
        class Udp(socketserver.BaseRequestHandler):
            def handle(self):
                msg,sock=self.request;sock.sendto(msg,self.client_address)
        class Http(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                self.send_response(200);self.end_headers();self.wfile.write(b'private http')
            def log_message(self,*a):pass
        def serve(cls,handler,tls=False):
            srv=scope.enter_context(cls(('127.0.0.1',0),handler))
            if tls:
                ctx=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER);ctx.load_cert_chain(root/'server.crt',root/'server.key');srv.socket=ctx.wrap_socket(srv.socket,server_side=True)
            threading.Thread(target=srv.serve_forever,daemon=True).start();scope.callback(srv.shutdown);return srv.server_address[1]
        pc_ip=next(d['Loopback'] for d in json.loads(request('/api/state'))['Devices'] if d['ID']=='pc')
        probe=lambda port:echo(port,pc_ip)
        def udp(dest=a,host=pc_ip):
            try:
                with socket.socket(socket.AF_INET,socket.SOCK_DGRAM) as s:
                    s.settimeout(1);data=os.urandom(22);s.sendto(data,(host,dest));return s.recv(100)==data
            except OSError:return False
        def get(port,tls=False):
            c=http.client.HTTPConnection(pc_ip,port,timeout=2)
            if tls:
                ctx=ssl.create_default_context(cafile=str(root/'ca.crt'))
                try:c.sock=ctx.wrap_socket(socket.create_connection((pc_ip,port),timeout=2),server_hostname='127.0.0.1')
                except OSError:return False
            try:c.request('GET','/');return c.getresponse().read()==b'private http'
            except (OSError,http.client.HTTPException):return False
            finally:c.close()
        # Same target and visitor port for TCP and UDP, one ACL entry.
        dual=free();svcport=service.server_address[1]
        dgram=scope.enter_context(socketserver.ThreadingUDPServer(('127.0.0.1',svcport),Udp))
        threading.Thread(target=dgram.serve_forever,daemon=True).start();scope.callback(dgram.shutdown)
        edit('service',ID='pc',Service='both',Protocol='tcp+udp',Port=svcport,Bind=dual)
        hp,sp=free(),free()
        for name,port,bind in [('udp',serve(socketserver.ThreadingUDPServer,Udp),a),('http',serve(http.server.ThreadingHTTPServer,Http),hp),('https',serve(http.server.ThreadingHTTPServer,Http,True),sp)]:
            edit('service',ID='pc',Service=name,Protocol=name,Port=port,Bind=bind)
        edit('add',ID='home',LAN=True)
        # Exported once, before any rule exists. Everything after this line is pushed.
        for id in ('pc','phone','home'):
            with zipfile.ZipFile(io.BytesIO(request('/api/profile',ID=id))) as z:z.extractall(root/id)
            assert '[[' not in (root/id/'frpc.toml').read_text()
        state=lambda:json.loads(request('/api/state'))
        procs={id:spawn(root/id,client,'-c','frpc.toml') for id in ('pc','phone')}
        try:
            retry(lambda:all(d['Online'] for d in state()['Devices'] if d['ID']!='home'));time.sleep(.6)
            assert not any(map(probe,(a,b,extra,dual))) and not udp(dual);print('controlled devices isolated by default')
            edit('grant',From='phone',Target='pc.both');retry(lambda:probe(dual));retry(lambda:udp(dual));assert not probe(a) and not probe(b)
            with socket.create_connection((pc_ip,dual),timeout=3) as live:
                live.sendall(b'q');assert live.recv(1)==b'q'
                edit('grant',From='phone',Target='pc.echo');retry(lambda:probe(a))
                live.sendall(b'z');assert live.recv(1)==b'z';print('new rule live without restart, existing connection kept')
                edit('revoke',From='phone',Target='pc.both')
                try:assert not live.recv(1)
                except ConnectionResetError:pass
            assert not probe(dual) and not udp(dual) and probe(a);print('live revoke, TCP and UDP')
            edit('disable',ID='phone');retry(lambda:not probe(a));edit('enable',ID='phone');retry(lambda:probe(a));print('disable and enable keep the rule')
            edit('disable',ID='phone');retry(lambda:not probe(a))
            procs['phone'].terminate();procs['phone'].wait(8) # The manager uses the same loopback ports in this test.
            procs['home']=spawn(root/'home',client,'-c','frpc.toml')
            for port in (a,extra,dual):retry(lambda:probe(port))
            retry(lambda:udp(dual));retry(lambda:get(hp));retry(lambda:get(sp,True));assert not state()['Rules'] or all(r['From']!='home' for r in state()['Rules'])
            print('manager reaches TCP, UDP, HTTP, HTTPS without rules')
            assert pc_ip.startswith('127.20.') and not echo(dual) and not udp(dual,'127.0.0.1')
            for kind in (socket.SOCK_STREAM,socket.SOCK_DGRAM):
                with socket.socket(socket.AF_INET,kind) as s:s.bind(('127.0.0.1',dual))
            print('Independent IP only; legacy TCP and UDP port unbound')
            moved=free();edit('update',ID='pc',Previous='other',Service='other',Protocol='tcp',Port=svcport,Bind=moved);retry(lambda:probe(moved));assert not probe(extra);print('visitor port moved live')
            second=scope.enter_context(socketserver.ThreadingTCPServer(('127.0.0.1',0),Echo));second.daemon_threads=True
            threading.Thread(target=second.serve_forever,daemon=True).start();scope.callback(second.shutdown)
            with socket.create_connection((pc_ip,moved),timeout=3) as live:
                live.sendall(b'q');assert live.recv(1)==b'q'
                edit('update',ID='pc',Previous='other',Service='重命名-服务',Protocol='tcp+udp',Port=second.server_address[1],Bind=moved)
                try:assert not live.recv(1)
                except ConnectionResetError:pass
            retry(lambda:probe(moved));print('service renamed, new target port and protocol live, old connection closed')
            edit('drop',ID='pc',Service='重命名-服务');retry(lambda:not probe(moved));assert probe(a);print('removed service gone, others untouched')
            # An unmodified frpc, or one started from an old export, must not get in.
            old=root/'old';old.mkdir()
            for f in ('ca.crt','client.crt','client.key'):(old/f).write_bytes((root/'pc'/f).read_bytes())
            (old/'frpc.toml').write_text((root/'pc'/'frpc.toml').read_text().replace('metadatas.managed = "1"\n',''))
            r=subprocess.run([client,'-c','frpc.toml'],cwd=old,capture_output=True,timeout=20);assert r.returncode and b'outdated client' in r.stdout+r.stderr;print('outdated client refused with a clear message')
        except Exception:
            for x in (root,root/'phone',root/'pc',root/'home'):(x/'run.log').exists() and print((x/'run.log').read_text(errors='replace')[-900:])
            raise
if __name__=='__main__':main(*sys.argv[1:])