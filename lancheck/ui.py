"""Use isolated local data and an ephemeral browser. Never open the user's browser profile."""
import re,socket,subprocess,sys,tempfile,tomllib,zipfile
from pathlib import Path
from playwright.sync_api import sync_playwright

CLIP="Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async v=>{window.copied=v}}})"

def check_device_ui(browser):
    # Exercise live-only states without connecting real devices or kicking a client.
    page=browser.new_page(viewport={'width':360,'height':740});page.set_default_timeout(3500)
    errors,edits=[],[];page.on('pageerror',lambda e:errors.append(str(e)))
    html=Path(__file__).resolve().parents[1]/'server'/'lan'/'index.html'
    page.route('http://ui.test/',lambda r:r.fulfill(path=html,content_type='text/html; charset=utf-8'))
    marker='<img src=x onerror=alert(1)>'
    desk=dict(Name='desk',Protocol='tcp+udp',Tunnel='stcp+sudp',Port=3389,Bind=21555,Loopback='127.20.0.2',LocalPort=21555,Status='unreachable',Channels={'desk':'unreachable','desk.udp':'registered'})
    device=dict(ID='pc',Label='书房',Online=True,LAN=False,Disabled=False,Loopback='127.20.0.2',Services=[desk],
        Info=dict(IP='192.0.2.5',OS='linux',Arch='amd64',Version='1.2.3',Since=1700000000,Heartbeat=1700000001,DuplicateAt=1700000002,DuplicateIP='192.0.2.9',
                  Sync='failed',Error=marker,RenewError='续期超时',Visits={'nas.media':'bind_failed'},Active=1,UpRate=1024,DownRate=2097152,TodayUp=3072,TotalDown=4096,
                  Connections=[dict(From='phone',Target='pc.desk',Since=1700000001,Up=5120,Down=6144)]))
    home=dict(ID='home',Label='管理电脑',Online=True,LAN=True,Disabled=False,Services=[],Info=dict(LoopbackSupport=True,Sync='synced',Visits={'pc.desk':'listening','pc.desk.udp':'listening'}))
    snapshot=dict(Devices=[device,home],Rules=[],Runtime=dict(DefaultHost='localhost',DefaultPort=6000),LAN='local',Streams=1,ClientVersion='1.2.4')
    page.route('**/api/state',lambda r:r.fulfill(json=snapshot))
    def record(route):edits.append(route.request.post_data_json);route.fulfill(json={})
    page.route('**/api/edit',record)
    page.goto('http://ui.test/');page.evaluate('load()');page.evaluate(CLIP)
    fits=lambda:page.evaluate('document.documentElement.scrollWidth<=innerWidth')
    pc=page.locator('[data-dev=pc]');state=pc.locator('.state');pc.wait_for()
    assert page.locator('#issues').inner_text()=='1 台有问题' and '目标端口连不上' in state.inner_text() and '客户端 1.2.3，可更新' in pc.inner_text()
    pc.get_by_role('button',name='书房',exact=True).click();detail=page.locator('#detail');text=detail.inner_text()
    for token in ('192.0.2.5','Linux','amd64','1.2.3','可更新到 1.2.4','2023','192.0.2.9','同步失败',marker,'续期超时','nas.media','监听失败',
                  '1 KiB/s','2 MiB/s','3 KiB','4 KiB','phone','书房.desk','5 KiB','6 KiB','TCP 目标端口连不上','UDP 已注册，未验证连通'):assert token in text,token
    assert not page.locator('#app img').count() and detail.evaluate('e=>e.scrollWidth<=e.clientWidth')
    device['Info']['UpRate']=7168;page.evaluate('load(true)');detail.get_by_text('7 KiB/s',exact=False).first.wait_for()
    kick=detail.locator('[data-op=kick]');kick.click();assert '自动重连' in page.locator('#editor').inner_text() and not edits
    page.keyboard.press('Escape');assert detail.is_visible() and not page.locator('#editor').is_visible()
    kick.click();page.locator('#save').click();page.locator('#editor').wait_for(state='hidden');assert edits==[{'Op':'kick','ID':'pc'}]
    page.locator('#closeDetail').click();assert fits()
    # The one-line answer follows whichever hop is broken.
    desk['Status']='ok';desk['Channels']['desk']='ok';device['Info'].update(Error='',RenewError='',Sync='synced')
    def expect(text,**visits):
        home['Info']['Visits'].update({k.replace('_','.'):v for k,v in visits.items()});page.evaluate('load()');state.get_by_text(text,exact=True).wait_for()
    expect('可连接');assert '未验证' in state.inner_text() and not page.locator('#issues').is_visible()
    expect('管理端监听失败',pc_desk='bind_failed');expect('正在下发',pc_desk='pending');expect('可连接',pc_desk='listening')
    home['Info']['LoopbackSupport']=False;expect('管理端需要更新');home['Info']['LoopbackSupport']=True
    home['Online']=False;expect('管理端离线');assert pc.locator('[data-op=probe]').is_disabled();home['Online']=True
    desk['Paused']=True;expect('已暂停');desk['Paused']=False;device['Online']=False;expect('设备离线');device['Online']=True;expect('可连接')
    # Copy, menu keyboard use, cards on narrow screens and the list/cards choice on wide ones.
    copy=page.get_by_role('button',name='复制 127.20.0.2:21555',exact=True);copy.press('Enter');page.locator('#toast').wait_for();assert page.evaluate('window.copied')=='127.20.0.2:21555'
    assert page.locator('[data-copy]').count()==1 and '127.0.0.1' not in page.locator('#devices').inner_text() and 'cards' in page.locator('#devices').get_attribute('class')
    more=pc.locator('.more');menu=page.locator('#menu');focused=lambda:page.evaluate('document.activeElement.textContent.trim()')
    more.press('Enter');assert focused()=='设备详情';page.keyboard.press('ArrowDown');assert focused()=='其他连接方式';page.keyboard.press('End');assert focused()=='移除服务'
    page.keyboard.press('Escape');assert not menu.is_visible() and focused()=='更多'
    more.click();assert menu.is_visible() and more.get_attribute('aria-expanded')=='true';more.click();assert not menu.is_visible()
    page.set_viewport_size({'width':1100,'height':740});page.locator('#devices.list').wait_for();assert pc.bounding_box()['height']<125 and pc.bounding_box()['y']<330 and fits()
    page.screenshot(path=sys.argv[2]+'/compact.png')
    page.locator('[data-view=cards]').click();page.locator('#devices.cards').wait_for();page.reload();page.locator('#devices').wait_for(state='attached');page.evaluate('load()');page.locator('#devices.cards').wait_for();page.locator('[data-view=list]').click()
    search=page.locator('#deviceSearch');search.fill('not-found');assert not page.locator('.dev').count();search.fill('21555');assert page.locator('.dev').count()==1
    page.locator('#clearFilter').click();assert search.input_value()=='' and page.locator('.dev').count()==2
    page.locator('#filterBtn').click();pick=page.get_by_label('设备状态',exact=True);pick.select_option('offline');assert not page.locator('.dev').count();pick.select_option('online');assert page.locator('.dev').count()==2
    assert fits() and not errors,errors
    # History: what is connected now, short retries folded into one entry, and one device at a time.
    import time
    now=int(time.time());conn=dict(From='home',Target='pc.desk',Since=now-125,Up=2048,Down=4096)
    device['Info'].update(Connections=[{**conn,'Up':4096,'Down':2048}],Since=now-600);home['Info'].update(Connections=[conn],Since=now-900)
    past=[dict(At=now-300-i*5,Kind='connection',Source='home',Target='pc.desk',Detail='',Duration=1,Up=0,Down=0) for i in range(30)]
    past[0]['Count']=7;past+=[dict(At=now-590,Kind='online',Source='192.0.2.5',Target='pc',Detail=''),dict(At=now-700,Kind='offline',Source='192.0.2.5',Target='pc',Detail='心跳超时'),dict(At=now-4300,Kind='online',Source='192.0.2.5',Target='pc',Detail='')]
    page.route('**/api/history',lambda r:r.fulfill(json=past));page.evaluate('load()');page.locator('#tab-4').click()
    live=page.locator('#historyLive .historyRow');old=page.locator('#historyRows .historyRow');old.first.wait_for()
    assert live.count()==1 and '管理电脑 → 书房 的 desk' in live.inner_text() and '已连 2 分' in live.inner_text() and '2 KiB' in live.inner_text(),live.all_inner_texts()
    folded=sum(int(n) for t in old.all_inner_texts() for n in re.findall(r'共 (\d+) 次',t));assert old.count()<=2 and folded==36,(old.count(),folded)
    device['Info']['Connections']=home['Info']['Connections']=None;page.evaluate('load(true)');page.get_by_text('现在没有连接',exact=True).wait_for()
    page.locator('[data-log=device]').click();assert live.count()==2 and '心跳超时' in old.all_inner_texts()[0] and '在线 1 小时' in old.all_inner_texts()[0],old.all_inner_texts()
    page.locator('#historyDevice').select_option('home');assert live.count()==1 and not old.count();page.locator('#historyDevice').select_option('')
    assert fits() and not errors,errors
    page.close();print('Live connections, folded history, device periods OK');print('Device details, link states, menu keyboard, copy, views and filters OK')

def free():
    with socket.socket() as s:s.bind(('127.0.0.1',0));return s.getsockname()[1]
with tempfile.TemporaryDirectory() as d,sync_playwright() as pw:
    port=free();url=f'http://127.0.0.1:{port}';data=Path(d)
    p=subprocess.Popen([sys.argv[1],'-admin',f'127.0.0.1:{port}','-port',str(free()),'-data',d],cwd=d,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    try:
        b=pw.chromium.launch(channel='msedge');page=b.new_context(viewport={'width':1040,'height':860}).new_page();page.set_default_timeout(3500)
        errors=[];page.on('pageerror',lambda e:errors.append(str(e)));page.goto(url)
        editor,detail=page.locator('#editor'),page.locator('#detail')
        def click(name):page.get_by_role('button',name=name,exact=True).first.click()
        def fill(name,val):editor.locator('[name='+name+']').fill(val)
        def check():
            # The list becomes cards on a media-query event just after a resize; overflow must not outlast it.
            for _ in range(20):
                if page.evaluate('document.documentElement.scrollWidth<=innerWidth'):return
                page.wait_for_timeout(50)
            raise AssertionError('horizontal overflow')
        def saved():editor.wait_for(state='hidden')
        assert not page.locator('#login input[type=file],#pick').count(),'file picker still present'
        secret=page.locator('#secret');assert secret.is_visible() and secret.get_attribute('type')=='password'
        secret.fill('example');click('显示');assert secret.get_attribute('type')=='text';click('隐藏');assert secret.get_attribute('type')=='password'
        secret.fill('  '+(data/'admin.key').read_text().strip()+'  ');secret.press('Enter')
        page.locator('#app').wait_for();page.reload();page.locator('#app').wait_for()
        assert (data/'admin.key').read_text().strip() not in page.evaluate('JSON.stringify([localStorage,sessionStorage])')
        assert page.evaluate("Math.abs(JSON.parse(localStorage.getItem('frp.lan.session')).Expires-Date.now()-72*3600000)<60000")
        other=page.context.new_page();other.goto(url);other.locator('#app').wait_for();other.close();print('72h session, refresh and new tab OK')

        assert [t.strip() for t in page.get_by_role('tab').all_text_contents()]==['连接','互访权限','历史','设置']
        def tab(name):x=page.get_by_role('tab',name=name,exact=True);x.click();assert x.get_attribute('aria-selected')=='true';check()
        tab('连接');page.keyboard.press('End');page.locator('#settingsForm').wait_for()
        page.locator('#endpoint').fill('edge.example.org');page.locator('#endpointPort').fill('10443');tab('连接');tab('设置');assert page.locator('#endpointPort').input_value()=='10443'
        assert '管理端和被控端' in page.locator('#settingsForm').inner_text() and '只限制网页面板' in page.locator('#netForm').inner_text()
        click('保存设置');page.get_by_text('edge.example.org:10443',exact=True).wait_for();page.reload();page.locator('#settingsForm').wait_for();assert page.locator('#endpoint').input_value()=='edge.example.org'
        nets=page.locator('#netRows input');click('添加网段');nets.last.fill('10.87.1.0/24');page.once('dialog',lambda d:d.accept());click('保存网段')
        page.locator('#toast',has_text='管理网段已保存').wait_for();page.reload();nets.nth(1).wait_for();assert nets.nth(1).input_value()=='10.87.1.0/24'
        page.locator('#netRows button').last.click();page.once('dialog',lambda d:d.accept());click('保存网段');page.locator('#toast',has_text='管理网段已保存').wait_for();page.reload();nets.first.wait_for();assert nets.count()==1
        page.screenshot(path=sys.argv[2]+'/settings.png',full_page=True);print('Settings and management networks OK');tab('连接')

        def dev(label):return page.locator('.dev').filter(has=page.get_by_role('heading',name=label,exact=True))
        def svc(label,name):return dev(label).locator(f'[data-svc="{name}"]')
        def open_detail(label):
            if not detail.is_visible():dev(label).get_by_role('button',name=label,exact=True).click()
            detail.get_by_role('heading',name=label,exact=True).wait_for()
        def act(label,op):open_detail(label);detail.locator(f'[data-op={op}]').first.click()
        def shut():page.locator('#closeDetail').click();detail.wait_for(state='hidden')
        def menu(label,name,op):svc(label,name).locator('.more').click();page.locator(f'#menu [data-op={op}]').click()
        ids={}
        for label in ('pc','phone'):
            click('添加设备');assert not page.locator('[name=ID]').count(),'manual device ID';fill('Label',label)
            if label=='pc':page.locator('[name=LAN]').check()
            click('保存设备');saved();detail.get_by_role('heading',name=label,exact=True).wait_for();ids[label]=detail.locator('[data-op=profile]').get_attribute('data-id');shut()
        pc,phone=ids['pc'],ids['phone'];assert pc!=phone and pc!='pc'
        act('pc','config');manager_conf=page.locator('#toml').input_value()
        assert 'edge.example.org' in manager_conf and '10443' in manager_conf
        click('取消');act('pc','profile')
        page.get_by_label('Windows x64',exact=True).check()
        with page.expect_download(timeout=20000) as mgr:click('下载 ZIP')
        with zipfile.ZipFile(mgr.value.path()) as z:
            for entry in ['frpc.toml','Windows/frpc.toml']:
                conf=tomllib.loads(z.read(entry).decode())
                assert conf['serverAddr']=='edge.example.org' and conf['serverPort']==10443
        saved();shut();print('Manager uses the configured domain in the editor and both profiles OK')
        ipOf=lambda owner:page.evaluate('owner=>state.Devices.find(d=>d.ID===owner).Loopback',owner)
        assert ipOf(phone).startswith('127.20.') and not ipOf(pc)
        act('pc','device');fill('Label','desktop');click('保存设备');saved();shut()
        def role(label,op):act(label,op);click('确认'+dict(promote='设为管理端',demote='降为被控端')[op]);saved();detail.locator('[data-op='+dict(promote='demote',demote='promote')[op]+']').wait_for()
        act('desktop','demote');assert '唯一的管理端' in editor.inner_text();click('取消');role('desktop','demote')
        act('desktop','service');assert ipOf(pc).startswith('127.20.') and ipOf(pc)!=ipOf(phone)
        assert editor.locator('select[name=Protocol] option').all_text_contents()==['TCP','UDP','TCP + UDP','HTTP','HTTPS','WebSocket','WebSocket TLS']
        fill('Port','3389');fill('Bind','1001');fill('Service','custom-1');hint=page.locator('#tunnel')
        for proto in ['tcp','udp','http','https','ws','wss','tcp+udp']:
            page.get_by_label('协议类型',exact=True).select_option(proto)
            assert ('只能确认已注册' in hint.inner_text())==(proto=='udp') and ('共用' in hint.inner_text())==(proto=='tcp+udp') and ('原样转发' in hint.inner_text())==(proto in ('http','https','ws','wss')),proto
            assert [editor.locator('[name='+n+']').input_value() for n in ('Service','Port','Bind')]==['custom-1','3389','1001']
        print('Protocol-only options and unchanged manual inputs OK')
        assert ipOf(pc)+':1001' in editor.inner_text();click('保存服务');saved();shut();svc('desktop','custom-1').wait_for()

        role('desktop','promote');assert ipOf(pc)+':1001' in detail.inner_text() and '其他管理端' in detail.inner_text();role('desktop','demote');shut();assert svc('desktop','custom-1').is_visible()
        print('Promote and demote with a published service OK')
        tab('互访权限');click('新增规则');page.locator('[name=From]').select_option(phone);click('确认放行');saved();revoke=page.locator('#rules [data-op=revoke]');revoke.wait_for();check()
        assert revoke.count()==1 and 'TCP + UDP' in page.locator('#rules').inner_text() and 'phone 可以访问 desktop' in page.locator('#rules').inner_text();page.screenshot(path=sys.argv[2]+'/ui.png',full_page=True)
        find=page.locator('#ruleSearch');find.fill('nosuchservice');assert not revoke.count();find.fill('custom-1');assert revoke.count()==1;tab('连接')
        open_detail('desktop');assert 'phone 可以访问这台的 custom-1' in detail.inner_text();shut();open_detail('phone');assert '这台可以访问 desktop 的 custom-1' in detail.inner_text();shut()

        open_detail('desktop');assert detail.get_by_role('button',name='导出客户端',exact=True).count()==1,'expected a single export action'
        act('desktop','profile');assert page.locator('#save').is_disabled();page.keyboard.press('Escape');assert not editor.is_visible() and detail.is_visible()
        act('desktop','profile');click('显示配置二维码');page.locator('#qrResult img').wait_for();assert page.locator('#qrResult img').count()==1;assert '私钥' in page.locator('#qrResult').inner_text() and page.locator('#save').is_disabled();click('隐藏二维码');assert not page.locator('#qrResult img').count()
        page.get_by_label('Windows x64',exact=True).check();page.get_by_label('Android APK',exact=True).check()
        with page.expect_download(timeout=20000) as got:click('下载 ZIP')
        assert re.fullmatch(r'desktop_[0-9]{8}_[0-9]{6}\.zip',got.value.suggested_filename),got.value.suggested_filename
        with zipfile.ZipFile(got.value.path()) as z:
            assert {'Windows/frpc.exe','Windows/启动.cmd','Windows/停止.cmd','frpc.toml','Android/FRP-WADB.apk'}<=set(z.namelist()) and z.testzip() is None
            assert not any(n.startswith(('macOS/','Linux/','iOS/')) for n in z.namelist());cfg=tomllib.loads(z.read('frpc.toml').decode())
        assert cfg['serverAddr']=='edge.example.org' and cfg['serverPort']==10443 and cfg['metadatas']=={'managed':'1'} and 'proxies' not in cfg and 'visitors' not in cfg
        print('Export: modal, cancel, multi-select, filename, identity only OK');check_device_ui(b)
        def profile_only():
            act('desktop','profile');only=page.get_by_label('仅配置',exact=True);boxes=page.locator('[name=platform]:checked')
            click('全选');assert boxes.count()==4;only.check();assert not boxes.count()
            page.get_by_label('Linux',exact=True).check();assert not only.is_checked();only.check();assert not boxes.count()
            with page.expect_request('**/api/profile') as req,page.expect_download() as dl:click('下载 ZIP')
            assert req.value.method=='POST' and req.value.post_data_json=={'ID':pc} and re.fullmatch(r'desktop_[0-9]{8}_[0-9]{6}\.zip',dl.value.suggested_filename)
            with zipfile.ZipFile(dl.value.path()) as z:
                assert sorted(z.namelist())==['ca.crt','client.crt','client.key','frpc.toml'] and z.testzip() is None;saved();return z.read('client.crt')
        old=profile_only();assert not detail.locator('[data-op=kick]').count(),'kick offered for an offline device'
        act('desktop','resetidentity');assert '重新导出' in editor.inner_text();click('取消');assert profile_only()==old
        act('desktop','resetidentity')
        with page.expect_request('**/api/edit') as reset:click('确认重置身份')
        assert reset.value.post_data_json=={'Op':'resetidentity','ID':pc};saved();assert profile_only()!=old
        print('Config-only ZIP, mutual exclusion, identity reset and cancellation OK')

        act('desktop','config');toml=page.locator('#toml');toml.wait_for();text=toml.input_value();assert 'edge.example.org' in text and '[[' not in page.locator('#managed').input_value()
        toml.fill(text+'\ntransport.tls.enable = false');click('保存配置');page.locator('#invalid:not(:empty)').wait_for();assert toml.is_visible()
        page.set_viewport_size({'width':360,'height':740});check();assert editor.evaluate('e=>e.scrollWidth<=e.clientWidth')
        toml.fill(text.replace('edge.example.org','private.example.org').replace('10443','6060').replace('info','warn'));page.screenshot(path=sys.argv[2]+'/editmobile.png');click('保存配置');saved()
        page.reload();dev('desktop').wait_for();act('desktop','config');toml.wait_for();assert 'private.example.org' in toml.input_value();page.keyboard.press('Escape');page.set_viewport_size({'width':1040,'height':860})
        act('desktop','profile');page.get_by_label('Android APK',exact=True).check()
        with page.expect_download(timeout=20000) as dl:click('下载 ZIP')
        with zipfile.ZipFile(dl.value.path()) as z,tempfile.TemporaryDirectory() as tmp:
            cfg=tomllib.loads(z.read('frpc.toml').decode());assert cfg['serverAddr']=='private.example.org' and cfg['serverPort']==6060 and cfg['log']['level']=='warn' and cfg['transport']['tls']['enable']
            z.extractall(tmp);client=Path(__file__).resolve().parents[1]/'bin'/'frpc.exe'
            if client.is_file():subprocess.run([str(client),'verify','-c','frpc.toml'],cwd=tmp,check=True,capture_output=True);print('frpc verify on re-exported config OK')
        saved();act('desktop','config');toml.wait_for();click('恢复默认');click('保存配置');saved();act('desktop','config');toml.wait_for();assert 'edge.example.org' in toml.input_value();click('取消');shut()
        print('Device edit, TOML validation, load, save, reset OK')

        menu('desktop','custom-1','update');bind=editor.locator('[name=Bind]');assert bind.input_value()=='1001';fill('Bind','16009');click('保存修改');saved();svc('desktop','custom-1').get_by_text(ipOf(pc)+':16009',exact=True).wait_for()
        tab('互访权限');assert '16009' in page.locator('#rules').inner_text();tab('连接')
        for label,num in (('desktop','16001'),('phone','16002')):
            page.locator('#newSvc').click();page.get_by_label('提供服务的设备',exact=True).select_option(ids['pc' if label=='desktop' else 'phone']);fill('Service','shared');fill('Port','6000');fill('Bind','16001')
            if label=='phone':assert not bind.evaluate('e=>e.checkValidity()')
            fill('Bind',num);click('保存服务');saved();svc(label,'shared').get_by_text(':'+num,exact=False).wait_for()
        assert page.locator('.svc').count()==3
        page.locator('#newSvc').click();page.get_by_label('提供服务的设备',exact=True).select_option(pc);fill('Service','auto-test');fill('Port','6000');page.locator('#protocol').select_option('tcp+udp');assert bind.input_value()=='' and bind.evaluate('e=>e.checkValidity()'),'random default required'
        click('保存服务');saved();auto=svc('desktop','auto-test');auto.wait_for();num=re.search(r'127\.20\.\d+\.\d+:(2[0-9]{4})',auto.inner_text())[1]
        page.reload();auto.wait_for();menu('desktop','auto-test','update');assert bind.input_value()==num;click('重新随机');assert bind.input_value()=='';click('保存修改');saved();auto.get_by_text(':'+num,exact=False).wait_for(state='detached');assert '目标 6000' in auto.inner_text()
        menu('phone','shared','update');fill('Service','卡 券');assert not editor.locator('[name=Service]').evaluate('e=>e.checkValidity()');fill('Service','http-卡券');fill('Port','6002');page.locator('#protocol').select_option('udp');click('保存修改');saved();svc('phone','http-卡券').wait_for();assert 'UDP，目标 6002' in svc('phone','http-卡券').inner_text()
        act('desktop','device');assert not page.locator('#role').count();fill('Label','desktop-2');click('保存设备');saved();shut();dev('desktop-2').wait_for()
        print('Service edit, preserved rule, conflicts, random port persisted and rerolled OK')

        tab('设置');click('填入默认值');click('保存设置');page.locator('#exportInfo').get_by_text('127.0.0.1:',exact=False).wait_for()
        tab('历史');page.get_by_text('现在没有连接',exact=True).wait_for();page.get_by_role('button',name='设备在线',exact=True).click();page.get_by_text('没有在线的设备',exact=True).wait_for()
        page.get_by_role('button',name='操作',exact=True).click();rows=page.locator('.historyRow');rows.first.wait_for();assert page.locator('#historyRows .day').first.inner_text().startswith(('今天','昨天'))
        page.locator('#historyDevice').select_option(phone);assert rows.count() and all('phone' in t or 'desktop' in t for t in rows.all_inner_texts());page.locator('#historyDevice').select_option('')
        page.locator('#historySearch').fill('添加服务：desktop-2');assert rows.count()>0;page.locator('#historySearch').fill('');tab('连接')
        act('desktop-2','organize');fill('Group','lab');page.locator('[name=Favorite]').check();click('保存分组');saved();shut();click('筛选')
        page.locator('#deviceGroup').select_option(label='lab');page.reload();dev('desktop-2').wait_for();assert not dev('phone').count() and page.locator('#filterBtn').inner_text()=='筛选（1）';click('清除筛选');dev('phone').wait_for()
        addr=svc('desktop-2','custom-1').locator('[data-copy]').get_attribute('data-copy')
        with page.expect_download() as quick:svc('desktop-2','custom-1').get_by_role('button',name='远程桌面',exact=True).click()
        assert quick.value.suggested_filename=='desktop-2.rdp'
        menu('desktop-2','custom-1','tools');assert page.locator('[data-tool]').all_inner_texts()==['ADB 命令','SSH 命令'] and page.locator('#toolValue').input_value()=='adb connect '+addr;page.locator('[data-tool="1"]').click();assert page.locator('#toolValue').input_value()=='ssh -p {1} {0}'.format(*addr.split(':'))
        with page.expect_download() as getrdp:page.locator('#rdp').click()
        for f in (quick,getrdp):rdp=f.value.path().read_text();assert 'full address:s:'+addr in rdp and 'redirectclipboard:i:1' in rdp and 'redirectprinters:i:1' in rdp and 'password' not in rdp.lower()
        page.locator('#cancel').click();one=svc('desktop-2','custom-1');menu('desktop-2','custom-1','pause');page.locator('#save').click();saved();one.locator('[data-op=resume]').wait_for();assert '已暂停' in one.inner_text()
        one.locator('[data-op=resume]').click();page.locator('#save').click();saved();one.locator('[data-op=resume]').wait_for(state='detached')
        print('History, persisted group filter, connection shortcuts, pause and resume OK')

        page.set_viewport_size({'width':360,'height':740})
        for name in ('设置','历史','连接','互访权限'):tab(name)
        page.screenshot(path=sys.argv[2]+'/mobile.png',full_page=True);revoke.click();click('确认撤销');saved();revoke.wait_for(state='detached');check();tab('连接')
        act('desktop-2','disable');click('确认停用');saved();detail.locator('[data-op=enable]').wait_for();shut();assert '设备已停用' in dev('desktop-2').inner_text()
        act('phone','remove');page.locator('#save').click();saved();detail.wait_for(state='hidden');dev('phone').wait_for(state='detached')
        click('退出');page.locator('#login').wait_for();assert not page.locator('.dev').count();page.reload();page.wait_for_load_state('networkidle');assert page.locator('#login').is_visible() and not errors,errors
        print('UI OK: device, service, grant, profile zip, revoke, disable, remove, logout, 360/1040px');b.close()
    finally:p.terminate();p.wait(6)
