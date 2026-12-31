"""Create the read-only, credential-free multi-platform payload adjacent to lanfrps."""
import sys,zipfile,hashlib,subprocess,struct
from pathlib import Path
root=Path(__file__).resolve().parents[1];exe=root/'bin/frpc.exe'
raw=exe.read_bytes();off=struct.unpack_from('<I',raw,60)[0]
if raw[:2]!=b'MZ' or raw[off:off+6]!=b'PE\x00\x00\x64\x86':raise ValueError('expected Windows amd64 PE')
# A stock frpc cannot log in here, so make sure the bundled one understands pushed tunnels.
if b'managed publish: ' not in raw:raise ValueError('build ./cmd/frpc first')
if sys.platform=='win32' and subprocess.check_output([exe,'-v']).strip()!=b'0.73.0-perm.5':raise ValueError('unexpected frpc version')
common="""$ErrorActionPreference='Stop'; $dir=(Get-Location).ProviderPath; $exe=[IO.Path]::Combine($dir,'frpc.exe'); $running=@(Get-Process -Name frpc -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe }); """
start="""if($running.Count){Write-Host 'FRPC already running in this folder.';exit 0}; & $exe verify -c frpc.toml; if($LASTEXITCODE -ne 0){exit 1}; $log=[IO.Path]::Combine($dir,'frpc.log'); function Lines{@(Get-Content -LiteralPath $log -ErrorAction SilentlyContinue)}; $n=(Lines).Count; $p=Start-Process -FilePath $exe -ArgumentList '-c','frpc.toml' -WorkingDirectory $dir -WindowStyle Hidden -PassThru; for($i=0;$i -lt 48;$i++){Start-Sleep -Milliseconds 250; $all=Lines; if($all.Count -lt $n){$n=0}; $new=@($all | Select-Object -Skip $n); if($p.HasExited){$new | Select-Object -Last 6 | Write-Host; Write-Host 'FRPC stopped. Details: frpc.log';exit 1}; if($new -match 'login to server success'){Write-Host 'FRPC connected, running in background.';exit 0}}; Write-Host 'FRPC is running in background. Details: frpc.log'"""
stop="""foreach($p in $running){if(!$p.HasExited -and $p.Path -eq $exe){$p.Kill();if(!$p.WaitForExit(5000)){throw 'Failed to stop FRPC'}}};Write-Host 'FRPC stopped in this folder.'"""
def script(action):
    return (r'''@echo off
setlocal DisableDelayedExpansion
cd /d "%~dp0" || exit /b 1
"%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe" -NoLogo -NoProfile -NonInteractive -Command "'''+common+action+'''"
if errorlevel 1 (
  echo FRPC error. Please check the extracted folder and frpc.toml.
  pause
  exit /b 1
)
exit /b 0
''').replace('\n','\r\n').encode('ascii')
targets={
 'macOS/x64/frpc':'darwin-amd64','macOS/arm64/frpc':'darwin-arm64',
 'Linux/x64/frpc':'linux-amd64','Linux/arm64/frpc':'linux-arm64','Linux/armv7/frpc':'linux-arm',
}
# Build when requested, otherwise consume the previously checked cross-builds.
if '--build' in sys.argv:
    import os
    sys.argv.remove('--build')
    for dest,name in targets.items():
        system,arch=name.removesuffix('.exe').split('-')
        subprocess.run([os.environ.get('GO','go'),'build','-tags=noweb','-trimpath','-buildvcs=false','-ldflags=-s -w','-o','bin/clients/'+name,'./cmd/frpc'],cwd=root,check=True,env=dict(os.environ,CGO_ENABLED='0',GOOS=system,GOARCH=arch,GOARM='7'))
notes="""FRP LAN · 多平台客户端 0.73.0-perm.5。只能使用本包内的客户端，官方 frpc 无法接入。
本包只属于一个设备。请完整解压到独立的本地目录，切勿把同一设备私钥复制到其他设备。
根目录：frpc.toml、client.crt、client.key、ca.crt。保留相对目录结构。只更新配置时可单独取这四个文件。

Windows x64：整个 Windows 文件夹可以单独复制运行。双击其中的「启动.cmd」「停止.cmd」。客户端在后台运行，没有窗口，日志在同目录的 frpc.log。停止只针对本目录。
macOS：打开 macOS 目录的「启动.command」；也可在解压根目录运行 sh macOS/启动.command。适用于 Apple Silicon、Intel。未公证；若系统拦截，在「隐私与安全性」中允许。
Linux：在解压根目录运行 sh Linux/start.sh 。支持 x86_64、ARM64、ARMv7。
Android 10+（ARM64）：安装 Android/FRP-WADB.apk，在应用中扫描面板上的配置二维码，或直接导入整个 ZIP，确认接入地址后手动启动。默认按面板固定端口连接。Android 11+ 可在启动前点「调试端口」选择自动识别，填写专用 TCP 服务名。请勿安装来历不明的 APK。
手机先打开无线调试，在面板给它添加一个 TCP 服务，端口填无线调试的连接端口（不是配对端口）。固定模式下，连接端口变化只需修改面板；自动模式下，APP 会跟随本机无线调试端口变化。两种模式都不用重新导出。APP 不会开启系统无线调试，也不代替 ADB 配对；使用后停止隧道并关闭调试。导出包含设备私钥，请妥善保存并删除多余副本。
macOS、Linux 前台运行，按 Ctrl+C 停止。请勿同时启动多份。
iPhone / iPad：目前不支持，见 iOS/导入说明.txt。

每台设备只需导出一次。服务、端口和权限由服务端下发，面板修改后立即生效。管理端可访问全部被控设备，仅连接面板「服务」中的 127.20.x.x:访问端口。
客户端校验与登录是两件事。无法连接时检查网络、接入地址、授权及客户端日志。
"""
ios="""iPhone / iPad · 目前不支持。
服务和权限由服务端下发给本项目自带的客户端，App Store 里的第三方 FRP 应用不支持这种方式，无法接入。
"""
launch=r"""#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
case "$(uname -m)" in
  x86_64|amd64) cpu=x64 ;;
  arm64|aarch64) cpu=arm64 ;;
  armv7*) cpu=armv7 ;;
  *) echo 'Unsupported architecture' >&2; exit 1 ;;
esac
exe="./@OS@/$cpu/frpc"
if [ ! -f "$exe" ]; then echo 'Unsupported CPU or incomplete extraction' >&2; exit 1; fi
chmod 600 client.key frpc.toml
chmod 700 "$exe"
"$exe" verify -c frpc.toml
printf 'Starting FRPC, press Ctrl+C to stop.\n'
exec "$exe" -c frpc.toml
"""
out=Path(sys.argv[1]) if len(sys.argv)>1 else exe.parent/'frpc-all.zip'
apk=root/'bin/FRP-WADB.apk'
# The APK is built separately, a stale engine logs in but never receives access entries.
if b'0.73.0-perm.5' not in (root/'bin/clients/android-arm64').read_bytes():raise ValueError('unexpected Android core')
for name in targets.values():
    if b'0.73.0-perm.5' not in (root/'bin/clients'/name).read_bytes():raise ValueError('outdated client: '+name)
with zipfile.ZipFile(apk) as app:
    assert app.testzip() is None and app.read('lib/arm64-v8a/libfrpc.so')==(root/'bin/clients/android-arm64').read_bytes()
    assert not any(n.endswith(('.key','.toml','.p12','.crt','.jks')) for n in app.namelist())
    assert b'APK Sig Block 42' in apk.read_bytes(), 'sign and verify release APK first'
sha=[]
with zipfile.ZipFile(out,'w',compression=zipfile.ZIP_DEFLATED,compresslevel=4) as z:
    def add(path,data,mode=0o600):
        entry=zipfile.ZipInfo(path);entry.create_system=3;entry.external_attr=(0o100000|mode)<<16
        z.writestr(entry,data,compress_type=zipfile.ZIP_DEFLATED,compresslevel=4)
        sha.append(hashlib.sha256(data).hexdigest()+'  '+path)
    add('Android/FRP-WADB.apk',apk.read_bytes())
    add('Windows/frpc.exe',raw,0o700)
    for dest,name in targets.items():
        data=(root/'bin/clients'/name).read_bytes()
        if dest.startswith('macOS'):
            assert data[:4]==bytes.fromhex('cffaedfe') and struct.unpack_from('<I',data,4)[0]==(0x100000c if 'arm64' in dest else 0x1000007)
        else:
            assert data[:4]==b'\x7fELF' and struct.unpack_from('<H',data,18)[0]=={'x64':62,'armv7':40,'arm64':183}[dest.split('/')[1]]
        add(dest,data,0o700)
    for osname,fn in [('macOS','启动.command'),('Linux','start.sh')]:
        add(osname+'/'+fn,launch.replace('@OS@',osname).encode(),0o700)
    add('Windows/启动.cmd',script(start));add('Windows/停止.cmd',script(stop))
    add('使用说明.txt',notes.encode('utf-8-sig'));add('iOS/导入说明.txt',ios.encode('utf-8-sig'));add('LICENSE.txt',(root/'LICENSE').read_bytes())
    add('SHA256SUMS.txt',('\n'.join(sha)+'\n').encode())
print('payload bytes',out.stat().st_size,'entries',len(sha))