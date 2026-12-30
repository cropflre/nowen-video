# Reproducible real-HTTP release smoke, uses only disposable synthetic fixtures.
import os, json, time, socket, tempfile, subprocess, secrets, urllib.request, urllib.error, urllib.parse, pathlib, shutil
import argparse
parser = argparse.ArgumentParser(description="Nowen Video synthetic end-to-end scan, playback, subtitle and danmaku smoke")
parser.add_argument("--server-binary", required=True, type=pathlib.Path)
parser.add_argument("--version", required=True)
args = parser.parse_args()
binary = args.server_binary.resolve(strict=True)
ffmpeg = shutil.which("ffmpeg")
ffprobe = shutil.which("ffprobe")
if not ffmpeg or not ffprobe:
    parser.error("ffmpeg and ffprobe must be available on PATH")
# Intentionally disposable; never run with existing media or a user's database.
tmp = tempfile.TemporaryDirectory(prefix="nowen-video-release-smoke-")
runtime = pathlib.Path(tmp.name)
fixtures = runtime / "fixtures"
data = runtime / "data"
cache = runtime / "cache"
data.mkdir()
cache.mkdir()
for letter in ("a", "b"):
    library = fixtures / ("library-" + letter)
    library.mkdir(parents=True)
    subtitle = library / "QA Sample.srt"
    subtitle.write_text("1\n00:00:00,000 --> 00:00:02,000\nNOWEN QA synthetic subtitle " + letter.upper() + "\n")
    subprocess.run([
        ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
        "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=24:duration=3",
        "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=3",
        "-i", str(subtitle), "-map", "0:v", "-map", "1:a", "-map", "2:s",
        "-c:v", "libx264", "-preset", "ultrafast", "-threads", "1",
        "-pix_fmt", "yuv420p", "-c:a", "aac", "-c:s", "srt", "-shortest",
        str(library / "QA Sample.mkv")
    ], check=True, timeout=30)
with socket.socket() as s:
    s.bind(('127.0.0.1',0)); port=s.getsockname()[1]
secret=secrets.token_urlsafe(32)
config={'app': {'port':port,'data_dir':str(data),'ffmpeg_path':ffmpeg,'ffprobe_path':ffprobe,'debug':False},'database':{'db_path':str(data/'nowen.db')},'cache':{'cache_dir':str(cache)},'registration':{'enabled':False},'ai':{'enabled':False},'emby':{'enable_compat':True,'enable_auto_discovery':False}}
(runtime/'config.yaml').write_text(json.dumps(config)) # valid YAML
env=os.environ.copy();env.update({'NOWEN_DESKTOP_RUNTIME':'1','NOWEN_DESKTOP_RUNTIME_TOKEN':secret,'NOWEN_APP_PORT':str(port),'NOWEN_APP_DATA_DIR':str(data),'NOWEN_CACHE_CACHE_DIR':str(cache),'NOWEN_DATABASE_DB_PATH':str(data/'nowen.db'),'NOWEN_VERSION':args.version,'HOME':str(runtime)})
log = (runtime / 'server.log').open('w')
proc=subprocess.Popen([str(binary)],cwd=runtime,env=env,stdout=log,stderr=subprocess.STDOUT)
base=f'http://127.0.0.1:{port}'
token=''
def req(path,method='GET',body=None,auth=True,expected=(200,),raw=False,desktop=True):
    h={'Content-Type':'application/json'}
    if desktop:h['X-Nowen-Desktop-Token']=secret
    if auth and token:h['Authorization']=f'Bearer {token}'
    r=urllib.request.Request(base+path,data=json.dumps(body).encode() if body is not None else None,headers=h,method=method)
    try:
      with urllib.request.urlopen(r,timeout=12) as response: status=response.status; b=response.read(); headers=response.headers
    except urllib.error.HTTPError as e:status=e.code; b=e.read(); headers=e.headers
    if status not in expected:raise AssertionError(f'{method} {path.split("?")[0]} status {status}, expected {expected}')
    return (status,b,headers) if raw else (json.loads(b) if b else {})
def q(**kwargs):return '?'+urllib.parse.urlencode(kwargs)
try:
    for _ in range(50):
      try:
        h=req('/api/health',auth=False);break
      except (OSError,AssertionError):time.sleep(.4)
    else:raise RuntimeError('isolated server did not become available')
    reported = h.get('version', h.get('data', {}).get('version')); assert reported == args.version; print('PASS loopback health:', reported)
    s=req('/api/auth/status',auth=False)['data']; assert s['initialized']; import sqlite3
    with sqlite3.connect('file:'+str(data/'nowen.db')+'?mode=ro',uri=True) as db:
      assert db.execute('select username,role from users').fetchall()==[('admin','admin')], 'unexpected data: stop'
      tables = {row[0] for row in db.execute("SELECT name FROM sqlite_master WHERE type='table'")}
      required = {'media_series_evidences', 'collection_exclusions'}
      assert required <= tables, f'missing scan tables at startup: {required - tables}'
    print('PASS fresh temporary database isolation (auto-created test admin only)')
    reg=req('/api/auth/login',method='POST',body={'username':'admin','password':'admin123'},auth=False); token=reg['token']; assert reg['user']['role']=='admin';pw=secrets.token_urlsafe(18)
    req('/api/auth/password',method='PUT',body={'old_password':'admin123','new_password':pw});token=req('/api/auth/login',method='POST',body={'username':'admin','password':pw},auth=False)['token'];print('PASS disposable admin login and first-password rotation')
    req('/api/media',auth=False,expected=(401,403),raw=True);print('PASS unauthenticated media denied')
    ids=[]
    for letter in ['a','b']:
      payload={'name':'QA library '+letter,'path':str(fixtures/('library-'+letter)),'type':'movie','enable_file_filter':False,'min_file_size':0,'prefer_local_nfo':True,'auto_scrape_metadata':False,'auto_download_sub':False,'enable_file_watch':False,'auto_organize_mode':'off','is_private':letter=='b'}
      lib=req('/api/libraries',method='POST',body=payload,expected=(201,))['data']; ids.append(lib['id'])
      req('/api/libraries/'+lib['id']+'/scan',method='POST',body={},expected=(200,202))
    matches={}
    for _ in range(90):
      for letter,lib in zip(['a','b'],ids):
        for x in (req('/api/media'+q(library_id=lib,size=100)).get('data') or []):
          if str(x.get('file_path','')).endswith('QA Sample.mkv'):matches[letter]=x
      scan = req('/api/libraries/scan-status')
      assert not scan.get('failures'), scan['failures']
      if len(matches)==2 and not scan['data']:break
      time.sleep(.5)
    else:
      raise AssertionError('scan did not finish with both synthetic movies in the library index')
    with sqlite3.connect('file:'+str(data/'nowen.db')+'?mode=ro',uri=True) as db:
      checked = {row[0] for row in db.execute('SELECT media_id FROM media_series_evidences WHERE nfo_checked = 1')}
      assert checked == {x['id'] for x in matches.values()}, 'scan did not finish NFO evidence backfill'
    print('PASS two scanned libraries with same basename and persisted series evidence')

    mid = matches['a']['id']
    results = req('/api/search'+q(q='QA'))
    assert any(x['id'] == mid for x in results['data']), 'scanned movie missing from search'
    _, video, _ = req('/api/stream/'+mid+'/direct', raw=True)
    frame = subprocess.run([
        ffmpeg, '-v', 'error', '-xerror', '-i', 'pipe:0', '-map', '0:v:0',
        '-frames:v', '1', '-f', 'rawvideo', '-pix_fmt', 'yuv420p', 'pipe:1'
    ], input=video, stdout=subprocess.PIPE, check=True, timeout=15)
    assert len(frame.stdout) == 160 * 90 * 3 // 2, 'missing decoded video frame'
    print('PASS search and real HTTP direct playback with FFmpeg frame decode')
    for letter,x in matches.items():
      media=x['id']; tracks=req('/api/subtitle/'+media+'/tracks')['data']['embedded']; assert tracks
      index=tracks[0]['index']
      _,b,h=req('/api/subtitle/'+media+'/extract/'+str(index),raw=True);assert ('subtitle '+letter.upper()).encode() in b; assert 'private' in h.get('Cache-Control','').lower() and 'no-store' in h.get('Cache-Control','').lower(); print('PASS embedded subtitle isolated',letter)
      path=str(fixtures/('library-'+letter)/'QA Sample.srt')
      _,b,h=req('/api/subtitle/external'+q(media_id=media,path=path,format='raw'),raw=True);assert ('subtitle '+letter.upper()).encode() in b;print('PASS external subtitle own media',letter)
      other='b' if letter=='a' else 'a'
      req('/api/subtitle/external'+q(media_id=media,path=str(fixtures/('library-'+other)/'QA Sample.srt'),format='raw'),expected=(403,404),raw=True)
    print('PASS cross-library sidecar mismatch denied via real HTTP')
    req('/api/media/'+mid+'/danmaku',method='POST',body={'content':'NOWEN QA synthetic danmaku','position':1.0,'color':'#FFFFFF','mode':'scroll'},expected=(201,))
    items=req('/api/media/'+mid+'/danmaku');assert items.get('total',0)>=1;print('PASS create/list local danmaku')
    print('PASS real HTTP RC synthetic smoke (no production data)')
finally:
    proc.terminate()
    try:proc.wait(timeout=10)
    except subprocess.TimeoutExpired:proc.kill();proc.wait()
    log.close()
    tmp.cleanup()
