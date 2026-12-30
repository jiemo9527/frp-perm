"""Launch only temporary FRPC clients against an isolated loopback server on Windows."""
import sys,subprocess,urllib.request,urllib.error,io,json,socket,zipfile,hashlib,time,tempfile,os
from pathlib import Path

def free():
    with socket.socket() as s:s.bind(('127.0.0.1',0));return s.getsockname()[1]
def wait(pred):
    for _ in range(70):
        if pred():return
        time.sleep(.15)
    raise AssertionError('timed out waiting for test client')
def cmd(folder,verb):
    r=subprocess.run(['cmd.exe','/d','/c','.\\'+verb+'.cmd'],cwd=folder,stdin=subprocess.DEVNULL,capture_output=True,timeout=22)
    if r.returncode:raise AssertionError((verb,r.returncode,r.stdout[-300:],r.stderr[-300:]))
def windows(exe):
    """Titles of visible windows owned by this exe or its console host."""
    import ctypes
    from ctypes import wintypes as t
    out=subprocess.run(['powershell.exe','-NoProfile','-Command',"[Console]::OutputEncoding=[Text.Encoding]::UTF8;$p=@(Get-CimInstance Win32_Process|?{$_.ExecutablePath -eq '"+str(exe)+"'}).ProcessId;$p;Get-CimInstance Win32_Process|?{$_.ParentProcessId -in $p}|%{$_.ProcessId}"],capture_output=True,text=True,check=True).stdout
    pids={int(v) for v in out.split()};assert pids,'client not found';u=ctypes.windll.user32;found=[]
    @ctypes.WINFUNCTYPE(t.BOOL,t.HWND,t.LPARAM)
    def each(h,_):
        pid=t.DWORD();u.GetWindowThreadProcessId(h,ctypes.byref(pid));s=ctypes.create_unicode_buffer(300);u.GetWindowTextW(h,s,300)
        if u.IsWindowVisible(h) and (pid.value in pids or str(exe).lower() in s.value.lower()):found.append(s.value)
        return True
    u.EnumWindows(each,0);return found
with tempfile.TemporaryDirectory() as w:
    root=Path(w);admin=free();hub=free();base='http://127.0.0.1:'+str(admin)+'/api/'
    p=subprocess.Popen([sys.argv[1],'-admin',f'127.0.0.1:{admin}','-port',str(hub),'-data',w],cwd=w,stdout=subprocess.DEVNULL)
    folders=[]
    try:
        wait(lambda:(root/'admin.key').exists());time.sleep(.25)
        def api(path,auth=True,code=200,**kw):
            hdr={'Content-Type':'application/json'}
            if auth:hdr['Authorization']='Bearer '+(root/'admin.key').read_text().strip()
            try:
                with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(urllib.request.Request(base+path,headers=hdr,data=json.dumps(kw).encode() if kw else None),timeout=60) as res:
                    assert res.status==code
                    if path=='bundle':assert 'no-store' in res.headers['Cache-Control']
                    return res.read()
            except urllib.error.HTTPError as e:
                assert e.code==code,(path,e.code,code);return b''
        def online():return {d['ID'] for d in json.loads(api('state'))['Devices'] if d['Online']}
        api('bundle',False,401,ID='unit-a');api('bundle',True,400,ID='absent')
        for name in ['unit-a','unit-b']:
            api('edit',code=204,Op='add',ID=name)
            folder=root/('测试 FRP & 目录 '+name);folder.mkdir()
            if name=='unit-b':api('edit',code=204,Op='service',ID=name,Service='wadb',Protocol='tcp+udp',Port=5001)
            with zipfile.ZipFile(io.BytesIO(api('bundle',ID=name))) as z:
                assert z.testzip() is None
                assert set(z.namelist())>={'Windows/frpc.exe','macOS/arm64/frpc','macOS/x64/frpc','Android/FRP-WADB.apk','Linux/x64/frpc','Linux/arm64/frpc','Linux/armv7/frpc','frpc.toml','ca.crt','client.key','client.crt','Windows/启动.cmd','Windows/停止.cmd','使用说明.txt','LICENSE.txt'}
                assert z.read('Windows/frpc.exe')==(Path(__file__).resolve().parents[1]/'bin/frpc.exe').read_bytes()
                assert b'\r\n' in z.read('Windows/启动.cmd')
                assert {n for n in z.namelist() if n.startswith('Windows/')}=={'Windows/'+s for s in ['frpc.exe','启动.cmd','停止.cmd','frpc.toml','client.crt','client.key','ca.crt']}
                assert z.namelist()[:4]==['frpc.toml','ca.crt','client.crt','client.key'] and not any(n.endswith('.json') for n in z.namelist())
                for item in z.namelist():
                    if item.startswith('Windows/'):z.extract(item,folder)
            folder=folder/'Windows'
            with zipfile.ZipFile(io.BytesIO(api('profile',ID=name))) as z:
                assert len(z.namelist())==4 and all((folder/n).read_bytes()==z.read(n)+(b'log.to = "frpc.log"\n' if n=='frpc.toml' else b'') for n in z.namelist())
            subprocess.run([folder/'frpc.exe','verify','-c','frpc.toml'],cwd=folder,capture_output=True,check=True)
            folders.append(folder);cmd(folder,'启动');wait(lambda:name in online())
            assert not windows(folder/'frpc.exe'),'visible client window';assert 'login to server success' in (folder/'frpc.log').read_text(encoding='utf-8')
        cmd(folders[0],'启动');assert online()=={'unit-a','unit-b'}
        cmd(folders[0],'停止');wait(lambda:online()=={'unit-b'});cmd(folders[0],'停止');assert online()=={'unit-b'}
        cmd(folders[1],'停止');wait(lambda:not online());folders.clear()
        # A client that cannot connect must report failure instead of vanishing silently.
        bad=root/'bad';bad.mkdir()
        for f in root.glob('测试*unit-b/Windows/*'):
            if f.name!='frpc.log':(bad/f.name).write_bytes(f.read_bytes())
        (bad/'frpc.toml').write_text((bad/'frpc.toml').read_text().replace(f'serverPort = {hub}',f'serverPort = {free()}'))
        r=subprocess.run(['cmd.exe','/d','/c','.\\启动.cmd'],cwd=bad,stdin=subprocess.DEVNULL,capture_output=True,timeout=40);assert r.returncode==1 and b'frpc.log' in r.stdout and b'connect to server error' in r.stdout,r.stdout[-500:]
        print('hidden window, log file and failure message OK')
        api('edit',code=204,Op='disable',ID='unit-a');api('bundle',True,400,ID='unit-a')
        print('PASS all-in-one ZIP, standalone verify, two clients online, duplicate start, path-scoped stop, repeated stop, disabled + anonymous rejected')
    finally:
        for f in folders:
            try:cmd(f,'停止')
            except Exception:pass
        p.terminate();p.wait(timeout=5)
