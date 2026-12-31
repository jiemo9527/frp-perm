"""Build an allow-listed, credential-free Docker context from this checkout."""
from pathlib import Path
import hashlib, io, os, shutil, subprocess, sys, zipfile

root = Path(__file__).resolve().parents[1]
os.chdir(root)
arch = sys.argv[1] if len(sys.argv)>1 else 'amd64'
if arch not in ('amd64','arm64'): raise SystemExit('use amd64 or arm64')
out = root/'bin'/('image-'+arch)
out.mkdir(parents=True, exist_ok=True)
if set(p.name for p in out.iterdir()) - {'Dockerfile','lanfrps','lanhealth','frpc-all.zip','LICENSE'}:
    raise SystemExit('Unexpected files in Docker context')
if any(p.is_symlink() for p in out.iterdir()): raise SystemExit('Symlinks not permitted')

def build(osname, cpu, path, pkg):
    subprocess.run([os.environ.get('GO','go'),'build','-tags=noweb','-trimpath','-buildvcs=false','-ldflags=-s -w','-o',path,'./cmd/'+pkg],check=True,env=dict(os.environ,CGO_ENABLED='0',GOOS=osname,GOARCH=cpu))

for name in ['lanfrps','lanhealth']: build('linux',arch,out/name,name)
apk = (root/'docker/FRP-WADB.apk').read_bytes()
if hashlib.sha256(apk).hexdigest()!='2a576149d56859cca5326231eac2ea8722063c500b24aae276d37c845565105c': raise SystemExit('Unexpected APK digest')
(root/'bin/clients').mkdir(exist_ok=True)
(root/'bin/FRP-WADB.apk').write_bytes(apk)
with zipfile.ZipFile(io.BytesIO(apk)) as z:
    (root/'bin/clients/android-arm64').write_bytes(z.read('lib/arm64-v8a/libfrpc.so'))
build('windows','amd64',root/'bin/frpc.exe','frpc')
subprocess.run([sys.executable,'lancheck/pack_clients.py','--build',out/'frpc-all.zip'],check=True)
with zipfile.ZipFile(out/'frpc-all.zip') as z:
    if z.testzip() or any(p.endswith(('.key','.crt','.pem','.toml','.p12','.jks','.json')) for p in z.namelist()):
        raise SystemExit('Unexpected file in client bundle')
for name in ['lanfrps','lanhealth']: (out/name).chmod(0o555)
shutil.copyfile(root/'LICENSE',out/'LICENSE')
shutil.copyfile(root/'docker/Dockerfile',out/'Dockerfile')