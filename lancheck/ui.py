"""Use isolated local data and an ephemeral browser. Never open the user's browser profile."""
import subprocess,sys,tempfile,time,socket,urllib.request
from pathlib import Path
from playwright.sync_api import sync_playwright

def check_device_ui(browser):
    # Exercise live-only states without connecting real devices or kicking a client.
    page = browser.new_page(viewport={'width': 360, 'height': 740})
    page.set_default_timeout(3500)
    errors, edits = [], []
    page.on('pageerror', lambda e: errors.append(str(e)))
    html = Path(__file__).resolve().parents[1]/'server'/'lan'/'index.html'
    page.route('http://ui.test/', lambda r: r.fulfill(path=html, content_type='text/html; charset=utf-8'))
    marker = '<img src=x onerror=alert(1)>'
    device = dict(ID='pc', Label='书房', Online=True, LAN=False, Disabled=False,
        Services=[dict(Name='desk', Protocol='tcp+udp', Tunnel='stcp+sudp', Port=3389, Bind=21555,
                       Status='unreachable', Channels={'desk':'unreachable','desk.udp':'registered'})],
        Info=dict(IP='192.0.2.5', OS='linux', Arch='amd64', Version='1.2.3', Since=1700000000,
                  Heartbeat=1700000001, DuplicateAt=1700000002, DuplicateIP='192.0.2.9',
                  Sync='failed', Revision='a'*64, Ack='b'*64, Error=marker, RenewError='续期超时',
                  Visits={'nas.media':'bind_failed'}, Active=1, UpRate=1024, DownRate=2097152,
                  TodayUp=3072, TotalDown=4096, Connections=[dict(From='phone', Target='pc.desk',
                  Since=1700000001, Up=5120, Down=6144)]))
    snapshot = dict(Devices=[device], Rules=[], Runtime=dict(DefaultHost='localhost',DefaultPort=6000), LAN='local', Streams=1)
    page.route('**/api/state', lambda r: r.fulfill(json=snapshot))
    def record(route):
        edits.append(route.request.post_data_json)
        route.fulfill(json={})
    page.route('**/api/edit', record)
    page.goto('http://ui.test/')
    page.evaluate('load()')
    details = page.locator('#devices details')
    assert details.count() == 1, 'missing device details'
    details.locator('summary').click()
    text = details.inner_text()
    for token in ('192.0.2.5','linux','amd64','1.2.3','2023','192.0.2.9','同步失败',marker,
                  '续期超时','nas.media','绑定失败','1 KiB/s','2 MiB/s','3 KiB','4 KiB',
                  'phone','pc.desk','5 KiB','6 KiB'):
        assert token in text, token
    assert not page.locator('#devices img').count()
    device['Info']['UpRate'] = 7168
    page.get_by_text('刷新状态', exact=True).click()
    details.get_by_text('7 KiB/s', exact=False).first.wait_for()
    assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
    kick = details.locator('[data-op=kick]')
    kick.click()
    assert '自动重连' in page.locator('dialog').inner_text() and not edits
    page.keyboard.press('Escape')
    kick.click(); page.locator('#save').click(); page.locator('dialog').wait_for(state='hidden')
    assert edits == [{'Op':'kick','ID':'pc'}]
    page.locator('#tab-1').click()
    page.get_by_label('服务状态',exact=True).select_option('offline')
    assert not page.locator('#services .entry').count()
    page.get_by_label('服务状态',exact=True).select_option('error')
    assert page.locator('#services .entry').count()==1
    page.evaluate("Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async v=>{window.copied=v}}})")
    page.locator('#services [data-copy]').press('Enter')
    assert page.evaluate('window.copied')=='127.0.0.1:21555'
    text = page.locator('#services').inner_text()
    assert '不可达' in text and '已注册' in text and '未验证' in text
    assert page.evaluate('document.documentElement.scrollWidth <= innerWidth') and not errors, errors
    page.set_viewport_size({'width':1100,'height':740})
    assert page.locator('#pane-1').bounding_box()['y']<185
    assert page.locator('#services .entry').first.bounding_box()['height']<80
    page.screenshot(path=sys.argv[2]+'/compact.png')
    page.locator('#serviceSearch').fill('not-found');assert page.locator('#services .entry').count()==0
    page.locator('#serviceSearch').fill('21555');assert page.locator('#services .entry').count()==1
    page.locator('#tab-0').click();page.get_by_label('设备状态',exact=True).select_option('offline');assert not page.locator('#devices .entry').count()
    page.get_by_label('设备状态',exact=True).select_option('online');assert page.locator('#devices .entry').count()==1
    page.close()
    print('Device details, refresh, escaping, kick and dual-channel statuses OK')

def free():
    with socket.socket() as s:s.bind(('127.0.0.1',0));return s.getsockname()[1]
with tempfile.TemporaryDirectory() as d, sync_playwright() as pw:
    port=free();url=f'http://127.0.0.1:{port}';data=Path(d)
    p=subprocess.Popen([sys.argv[1],'-admin',f'127.0.0.1:{port}','-port',str(free()),'-data',d],cwd=d,stdout=subprocess.DEVNULL)
    try:
        b=pw.chromium.launch(channel='msedge');page=b.new_context(viewport={'width':1040,'height':860}).new_page();page.set_default_timeout(3500)
        errors=[];page.on('pageerror',lambda e:errors.append(str(e)));page.goto(url)
        def click(name):page.get_by_role('button',name=name,exact=True).first.click()
        def fill(name,val):page.locator('dialog [name='+name+']').fill(val)
        def check():assert page.evaluate('document.documentElement.scrollWidth<=innerWidth')
        assert not page.locator('#login input[type=file],#pick').count(), 'file picker still present'
        secret=page.locator('#secret');assert secret.is_visible() and secret.get_attribute('type')=='password'
        secret.fill('example');click('显示');assert secret.get_attribute('type')=='text';click('隐藏');assert secret.get_attribute('type')=='password'
        secret.fill('  '+(data/'admin.key').read_text().strip()+'  ');secret.press('Enter')
        page.locator('#app').wait_for();page.reload();page.locator('#app').wait_for()
        assert (data/'admin.key').read_text().strip() not in page.evaluate('JSON.stringify([localStorage,sessionStorage])')
        assert page.evaluate("Math.abs(JSON.parse(localStorage.getItem('frp.lan.session')).Expires-Date.now()-72*3600000)<60000")
        other=page.context.new_page();other.goto(url);other.locator('#app').wait_for();other.close()
        print('72h session, refresh and new tab OK')
        tabs=['设备','服务','访问规则','系统设置']
        def tab(i):
            x=page.get_by_role('tab',name=tabs[i],exact=True);x.click();assert x.get_attribute('aria-selected')=='true';check()
        assert [t.strip() for t in page.get_by_role('tab').all_text_contents()]==tabs,page.get_by_role('tab').all_text_contents()
        tab(0);page.keyboard.press('End');page.locator('#settingsForm').wait_for();page.locator('#endpoint').fill('edge.example.org');page.locator('#endpointPort').fill('10443');tab(1);tab(3);assert page.locator('#endpointPort').input_value()=='10443'
        click('保存设置');page.get_by_text('edge.example.org:10443',exact=True).wait_for();page.reload();page.locator('#settingsForm').wait_for();assert page.locator('#endpoint').input_value()=='edge.example.org'
        page.locator('#addNet').click();page.locator('#netRows input').last.fill('10.87.1.0/24');page.once('dialog',lambda d:d.accept());page.locator('#saveNet').click()
        page.wait_for_function("state.Networks?.includes('10.87.1.0/24')");page.reload();page.locator('#netRows input').nth(1).wait_for();assert page.locator('#netRows input').nth(1).input_value()=='10.87.1.0/24'
        page.locator('#netRows button').last.click();page.once('dialog',lambda d:d.accept());page.locator('#saveNet').click();page.wait_for_function('state.Networks.length===1')
        page.screenshot(path=sys.argv[2]+'/settings.png',full_page=True);tab(0)
        for id in ('pc','phone'):
            click('添加设备');assert not page.locator('[name=ID]').count(),'manual device ID';fill('Label',id)
            if id=='pc':page.locator('[name=LAN]').check()
            click('保存设备');page.locator('dialog').wait_for(state='hidden')
        def row(label):return page.locator('#devices .entry').filter(has=page.get_by_role('heading',name=label,exact=True))
        def action(label,op):return row(label).locator('[data-op='+op+']')
        action('pc','publisher').wait_for();pc=action('pc','profile').get_attribute('data-id');phone=action('phone','profile').get_attribute('data-id');assert pc!=phone and pc!='pc'
        action('pc','device').click();fill('Label','desktop');click('保存设备');action('desktop','publisher').wait_for()
        action('desktop','device').click();page.locator('#role').select_option('client');click('确认切换角色');page.locator('dialog').wait_for(state='hidden');action('desktop','service').wait_for()
        action('desktop','device').click();page.locator('#role').select_option('lan');click('确认切换角色');action('desktop','publisher').wait_for()
        click('改为被控端');click('确认转换');action('desktop','service').click()
        opts=page.locator('dialog select[name=Protocol] option').all_text_contents()
        assert opts==['TCP','UDP','TCP + UDP','HTTP','HTTPS','WebSocket','WebSocket TLS'],opts
        fill('Port','3389');fill('Bind','1001');fill('Service','custom-1')
        for proto in ['tcp','udp','http','https','ws','wss','tcp+udp']:
            page.get_by_label('协议类型',exact=True).select_option(proto)
            if proto=='tcp+udp':assert 'SUDP' in page.locator('#tunnel').inner_text()
            assert ('SUDP' if proto=='udp' else 'STCP') in page.locator('#tunnel').inner_text()
            assert [page.locator('[name='+n+']').input_value() for n in ('Service','Port','Bind')]==['custom-1','3389','1001']
        print('Protocol-only options and unchanged manual inputs OK')
        assert page.locator('[name=Port]').input_value()=='3389';assert page.locator('[name=Service]').input_value()=='custom-1'
        assert 'STCP' in page.locator('dialog').inner_text();fill('Bind','1001');assert '127.0.0.1:1001' in page.locator('dialog').inner_text();assert not page.locator('[name=LocalOnly]').count();click('保存服务')
        tab(1);page.locator('#services .entry').wait_for();assert 'custom-1' in page.locator('#services').inner_text();tab(2);click('新增规则');page.locator('[name=From]').select_option(phone);click('确认放行');page.locator('[data-op=revoke]').wait_for();check()
        assert page.locator('[data-op=revoke]').count()==1 and 'STCP' in page.locator('#rules').inner_text() and 'SUDP' in page.locator('#rules').inner_text()
        page.screenshot(path=sys.argv[2]+'/ui.png',full_page=True)
        page.locator('#ruleSearch').fill('nosuchservice');assert not page.locator('[data-op=revoke]').is_visible();page.locator('#ruleSearch').fill('custom-1');assert page.locator('[data-op=revoke]').is_visible();tab(0)
        assert row('desktop').get_by_role('button',name='导出',exact=True).count()==1 and not page.locator('[data-op=lite]').count(),'expected a single export action'
        import zipfile,tomllib,re
        action('desktop','profile').click();assert page.locator('#save').is_disabled() and page.locator('dialog').is_visible()
        page.keyboard.press('Escape');assert not page.locator('dialog').is_visible()
        action('desktop','profile').click();page.get_by_label('Windows x64',exact=True).check();page.get_by_label('Android APK',exact=True).check()
        with page.expect_download(timeout=20000) as info:click('下载 ZIP')
        assert re.fullmatch(r'desktop_[0-9]{8}_[0-9]{6}\.zip',info.value.suggested_filename),info.value.suggested_filename
        with zipfile.ZipFile(info.value.path()) as z:
            assert {'Windows/frpc.exe','Windows/启动.cmd','Windows/停止.cmd','frpc.toml','Android/FRP-WADB.apk'}<=set(z.namelist()) and z.testzip() is None
            assert not any(n.startswith(('macOS/','Linux/','iOS/')) for n in z.namelist())
            cfg=tomllib.loads(z.read('frpc.toml').decode())
        print('modal, cancel, multi-select, filename OK')
        check_device_ui(b)
        def profile_only():
            action('desktop','profile').click()
            only = page.get_by_label('仅配置', exact=True)
            boxes = page.locator('[name=platform]:checked')
            click('全选'); assert boxes.count() == 4
            only.check(); assert not boxes.count()
            page.get_by_label('Linux', exact=True).check(); assert not only.is_checked()
            only.check(); assert not boxes.count()
            with page.expect_request('**/api/profile') as req, page.expect_download() as dl:
                click('下载 ZIP')
            assert req.value.method == 'POST' and req.value.post_data_json == {'ID':pc}
            assert re.fullmatch(r'desktop_[0-9]{8}_[0-9]{6}\.zip', dl.value.suggested_filename)
            with zipfile.ZipFile(dl.value.path()) as z:
                assert sorted(z.namelist()) == ['ca.crt','client.crt','client.key','frpc.toml'] and z.testzip() is None
                return z.read('client.crt')
        old_cert = profile_only()
        row('desktop').locator('summary').click()
        assert not action('desktop','kick').count()
        action('desktop','resetidentity').click()
        assert '重新导出' in page.locator('dialog').inner_text()
        click('取消'); assert profile_only() == old_cert
        action('desktop','resetidentity').click()
        with page.expect_request('**/api/edit') as reset: click('确认重置身份')
        assert reset.value.post_data_json == {'Op':'resetidentity','ID':pc}
        page.locator('dialog').wait_for(state='hidden')
        assert profile_only() != old_cert
        row('desktop').locator('summary').click()
        print('Config-only ZIP, mutual exclusion, identity reset and cancellation OK')
        assert cfg['serverAddr']=='edge.example.org' and cfg['serverPort']==10443
        assert cfg['metadatas']=={'managed':'1'} and 'proxies' not in cfg and 'visitors' not in cfg;print('Export holds identity only OK')
        action('desktop','config').click();editor=page.locator('#toml');editor.wait_for();text=editor.input_value();assert 'edge.example.org' in text and '[[' not in page.locator('#managed').input_value()
        editor.fill(text+'\ntransport.tls.enable = false');click('保存配置');page.locator('#invalid:not(:empty)').wait_for();assert editor.is_visible()
        page.set_viewport_size({'width':360,'height':740});check();assert page.evaluate('document.querySelector("dialog").scrollWidth<=document.querySelector("dialog").clientWidth')
        editor.fill(text.replace('edge.example.org','private.example.org').replace('10443','6060').replace('info','warn'));page.screenshot(path=sys.argv[2]+'/editmobile.png');click('保存配置');page.locator('dialog').wait_for(state='hidden');page.reload();action('desktop','config').click();assert 'private.example.org' in editor.input_value();page.keyboard.press('Escape');page.set_viewport_size({'width':1040,'height':860})
        action('desktop','profile').click();page.get_by_label('Android APK',exact=True).check()
        with page.expect_download(timeout=20000) as dl:click('下载 ZIP')
        with zipfile.ZipFile(dl.value.path()) as z:
            cfg=tomllib.loads(z.read('frpc.toml').decode());assert cfg['serverAddr']=='private.example.org' and cfg['serverPort']==6060 and cfg['log']['level']=='warn' and cfg['transport']['tls']['enable']
            with tempfile.TemporaryDirectory() as tmp:
                z.extractall(tmp);client=Path(__file__).resolve().parents[1]/'bin'/'frpc.exe'
                if client.is_file():subprocess.run([str(client),'verify','-c','frpc.toml'],cwd=tmp,check=True,capture_output=True);print('frpc verify on re-exported config OK')
        action('desktop','config').click();click('恢复默认');click('保存配置');page.locator('dialog').wait_for(state='hidden');action('desktop','config').click();assert 'edge.example.org' in editor.input_value();click('取消')
        tab(1);click('编辑服务');assert page.locator('dialog [name=Bind]').input_value()=='1001';fill('Bind','16009');click('保存修改');page.get_by_text('127.0.0.1:16009',exact=False).first.wait_for();tab(2);assert '16009' in page.locator('#rules').inner_text();tab(1)
        print('device edit, TOML validation/load/save/reset, bind edit with preserved rule OK')
        for owner,bind in [(pc,'16001'),(phone,'16002')]:
            page.locator('#newSvc').click();page.get_by_label('被控设备',exact=True).select_option(owner);fill('Service','shared');fill('Port','6000');fill('Bind','16001')
            if owner==phone:assert not page.locator('[name=Bind]').evaluate('(e)=>e.checkValidity()')
            fill('Bind',bind);click('保存服务');page.locator('#services').get_by_text('127.0.0.1:'+bind,exact=False).wait_for()
        assert page.locator('#services .entry').count()==3
        import re
        page.locator('#newSvc').click();fill('Service','auto-test');fill('Port','6000');page.locator('#protocol').select_option('tcp+udp');assert page.locator('[name=Bind]').input_value()=='' and page.locator('[name=Bind]').evaluate('e=>e.checkValidity()'),'random default required'
        click('保存服务');auto=page.locator('#services .entry').filter(has_text='auto-test');auto.wait_for();port=re.search(r'127\.0\.0\.1:(2[0-9]{4})',auto.inner_text())[1];assert ':6000' in auto.inner_text()
        page.reload();auto.wait_for();auto.get_by_text('编辑服务').click();assert page.locator('[name=Bind]').input_value()==port;click('重新随机');assert page.locator('[name=Bind]').input_value()=='';click('保存修改');page.locator('dialog').wait_for(state='hidden');page.locator('#services').get_by_text('127.0.0.1:'+port,exact=False).wait_for(state='detached');assert ':6000' in auto.inner_text();print('Auto bind persisted, reroll preserved :6000 OK')
        print('Service tab: two 6000 ports plus conflict warning OK')
        entry=page.locator('#services .entry').filter(has_text='127.0.0.1:16002');entry.get_by_text('编辑服务').click();fill('Service','second');fill('Port','6002');page.locator('#protocol').select_option('udp');click('保存修改');page.locator('#services').get_by_text('second',exact=True).wait_for();assert 'SUDP' in entry.inner_text() and ':6002' in entry.inner_text()
        tab(0);action('desktop','device').click();assert page.locator('#role').is_disabled();fill('Label','desktop-2');click('保存设备');action('desktop-2','service').wait_for();print('Existing services: rename, UDP + port change and role guards OK')
        tab(3);click('填入默认值');click('保存设置');page.locator('#exportInfo').get_by_text('127.0.0.1:',exact=False).wait_for()
        page.set_viewport_size({'width':360,'height':740});check()
        for i in [3,0,1,2]:tab(i)
        page.screenshot(path=sys.argv[2]+'/mobile.png',full_page=True);click('撤销');click('确认撤销');page.locator('[data-op=revoke]').wait_for(state='detached');check()
        tab(1);custom=page.locator('#services .entry').filter(has_text='custom-1');assert not custom.get_by_text('仅管理端').count();tab(0);click('停用');click('确认停用');page.get_by_role('button',name='启用',exact=True).wait_for();click('退出');page.locator('#login').wait_for();page.reload();page.wait_for_load_state('networkidle');assert page.locator('#login').is_visible() and not errors,errors
        print('UI OK: device, service, grant, profile zip, revoke, disable, logout, 360/1040px');b.close()
    finally:p.terminate();p.wait(6)