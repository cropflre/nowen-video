const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const outputDir = process.env.FAMILY_QA_DIR || fs.mkdtempSync(path.join(os.tmpdir(), 'nowen-family-qa-'));
fs.mkdirSync(outputDir, { recursive: true });
const fixture = path.join(outputDir, 'fixture.mp4');
execFileSync('ffmpeg', ['-loglevel','error','-f','lavfi','-i','color=c=navy:s=320x180:r=10','-t','120','-c:v','libx264','-pix_fmt','yuv420p','-movflags','+faststart','-y',fixture]);
const video = fs.readFileSync(fixture);
const base = process.env.FAMILY_BASE_URL || 'http://127.0.0.1:28917';
const movie = { id:'movie-1', library_id:'lib-1', title:'家庭示例电影', orig_title:'', media_type:'movie', duration:120, runtime:2, year:2026, rating:8.2, overview:'一家人的温暖故事。', genres:'家庭', poster_path:'fixture.jpg', backdrop_path:'fixture.jpg', video_codec:'h264', audio_codec:'', file_path:'/media/demo.mp4', file_size:12345, season_num:1, episode_num:2, subtitle_paths:'', trailer_url:'', mpaa:'PG' };
const items = Array.from({length:50}, (_,i)=>({type:'movie', media:{...movie,id:i?'movie-'+(i+1):movie.id,title:i?'家庭影片 '+(i+1):movie.title}}));
const svg = Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="640" height="360"><rect width="640" height="360" fill="#294c5b"/><circle cx="360" cy="130" r="65" fill="#f4c78e"/><path d="M0 360L240 180L440 360" fill="#528279"/></svg>');
const checks=[];
const fixturePairCode = sequence => 'ABCD-' + (2344 + sequence);
let browser;
(async()=>{
 browser=await chromium.launch({headless:true});
 async function setup({admin=false,child=false,mobile=false,empty=false,failHome=false,failBrowse=false,failInfo=false,unauthenticated=false,pairingState}={}) {
  const state={admin,child,mobile,empty,failHome,failBrowse,failInfo,policy:{child_mode:false,allowed_libraries:'',max_rating_level:'NC-17',daily_time_limit:0},rating:'',preferences:{large_text:false,subtitle_language:'auto',auto_play_next:true},invites:[],libraryCreates:0,scans:0};
  state.pairing=pairingState||{};state.devices=[{id:'device-current',name:'此浏览器',last_seen_at:new Date().toISOString()},{id:'device-living',name:'客厅设备',last_seen_at:new Date().toISOString()}];state.currentDevice='device-current';
  const ctx=await browser.newContext({viewport:mobile?{width:390,height:844}:{width:1440,height:1000},isMobile:mobile,hasTouch:mobile,locale:'zh-CN'});
  await ctx.addInitScript(({admin,child,unauthenticated})=>{
   if(!localStorage.getItem('nowen-auth'))localStorage.setItem('nowen-auth',JSON.stringify({state:unauthenticated?{token:null,isAuthenticated:false,user:null}:{token:'fixture-token',isAuthenticated:true,user:{id:admin?'admin':'viewer',username:'家人',role:admin?'admin':'user',child_mode:child}},version:0}));
   localStorage.setItem('nowen-i18n',JSON.stringify({state:{locale:'zh-CN'},version:0}));
  },{admin,child,unauthenticated});
  await ctx.route('**/api/**',async route=>{
   const request=route.request(); const url=new URL(request.url()); const p=url.pathname; if(!p.startsWith('/api/')) return route.continue();
   const json=(data,status=200)=>route.fulfill({status,contentType:'application/json',body:JSON.stringify(data)});
   if(p==='/api/ws') return route.abort();
   const fixtureUser=()=>request.headers()['authorization']==='Bearer paired-token'&&state.pairing.approvedUser?state.pairing.approvedUser:{id:admin?'admin':'viewer',username:'家人',role:admin?'admin':'user',child_mode:child,viewing_preferences:state.preferences};
   if(p==='/api/auth/login')return json({token:'fixture-token',user:fixtureUser()});
   if(p==='/api/auth/refresh')return json({error:'device revoked'},401);
   if(p==='/api/users/me/device-status')return state.forceDeviceRevoke?json({error:'device revoked'},401):json({data:{current_id:state.currentDevice}});
   if(p==='/api/users/me/devices')return json({data:state.devices,current_id:state.currentDevice});
   if(p==='/api/users/me/devices/revoke-all'){state.revokeAllCount=(state.revokeAllCount||0)+1;state.devices=[];return json({message:'revoked'});}
   if(p.startsWith('/api/users/me/devices/')&&request.method()==='DELETE'){
    if(state.failDeviceDelete)return json({error:'fixture failure'},503);
    state.deletedDevice=p.split('/').at(-1);state.devices=state.devices.filter(device=>device.id!==state.deletedDevice);return json({message:'revoked'});
   }
   if(p==='/api/auth/logout'){state.logoutCount=(state.logoutCount||0)+1;return json({message:'logout',server_revoked:true});}
   if(p==='/api/auth/device-pairing'){
    state.pairing.created=(state.pairing.created||0)+1;state.pairing.cancelled=false;state.pairing.approved=false;state.pairing.consumed=false;
    state.pairing.request={id:'pair-'+state.pairing.created,secret:'requester-secret-'+state.pairing.created,code:fixturePairCode(state.pairing.created),device_name:request.postDataJSON().device_name,expires_in_ms:300000};return json({data:state.pairing.request},201);
   }
   if(p==='/api/auth/device-pairing/cancel'){if(!state.pairing.consumed&&state.pairing.request?.id===request.postDataJSON().id)state.pairing.cancelled=true;return json({message:'cancelled'});}
   if(p==='/api/users/me/device-pairing/inspect')return json({data:{device_name:state.pairing.request?.device_name||'客厅平板',expires_at:new Date(Date.now()+300000).toISOString()}});
   if(p==='/api/users/me/device-pairing/approve'){state.pairing.approved=true;state.pairing.approvedUser=fixtureUser();return json({message:'approved'});}
   if(p==='/api/auth/device-pairing/status'){
    if(state.pairing.cancelled)return json({error:'expired'},404);
    if(state.pairing.consumed)return json({error:'consumed'},410);
    if(state.pairing.approved){state.pairing.consumed=true;return json({data:{status:'authorized',authorization:{token:'paired-token',user:state.pairing.approvedUser}}});}
    return json({data:{status:'pending'}});
   }
   const familyStatus=()=>({child_mode:child,allow_auto_play_next:Boolean(state.policy.allow_auto_play_next),day:'2026-10-27',timezone:'Asia/Shanghai',daily_limit_seconds:state.familyLimit||0,used_seconds:0,remaining_seconds:state.familyRemaining??state.familyLimit??0});
   if(p==='/api/users/me/family-controls') return json({data:familyStatus()});
   if(p==='/api/admin/system') return json({data:{version:'1.4.0',go_version:'fixture',os:'linux',arch:'amd64',cpus:4,goroutines:10,memory:{alloc_mb:16,total_alloc_mb:32,sys_mb:64,system_total_mb:2048},hw_accel:'none'}});
   if(p==='/api/users/me/viewing/start') {
    state.viewingStarts=(state.viewingStarts||0)+1;
    if(state.denyStart) return json({error:'今天的观看时间已用完，休息一下吧',code:'FAMILY_TIME_LIMIT'},403);
    return json({data:{...familyStatus(),lease_id:'lease-'+state.viewingStarts,expires_in_ms:Math.min(15,state.familyRemaining??15)*1000}});
   }
   if(p==='/api/users/me/viewing/renew') {
    state.viewingRenews=(state.viewingRenews||0)+1;
    if(state.failRenew) return json({error:'暂时无法确认观看时间，请稍后重试'},503);
    return json({data:{...familyStatus(),lease_id:request.postDataJSON().lease_id,expires_in_ms:15000}});
   }
   if(p==='/api/users/me/viewing/stop') {state.viewingStops=(state.viewingStops||0)+1;return json({data:familyStatus()});}
   if(state.failHome && ['/api/media/recent/mixed','/api/media/continue','/api/recommend'].includes(p)) return json({error:'fixture failure'},503);
   if(state.failBrowse && p==='/api/media/mixed') return json({error:'fixture failure'},503);
   if(state.failInfo && /\/stream\/[^/]+\/info$/.test(p)) return json({error:'fixture failure'},503);
   if(p==='/api/users/me') {
    if(request.method()==='GET' && state.profileDelay) await new Promise(resolve=>setTimeout(resolve,state.profileDelay));
    if(request.method()==='PUT' && state.failPreferences) return json({error:'fixture preferences failure'},503);
    if(request.method()==='PUT') state.preferences=request.postDataJSON().viewing_preferences || state.preferences;
    return json({data:fixtureUser()});
   }
   if(p==='/api/admin/permissions/child-test') {
    if(request.method()==='PUT') state.policy=request.postDataJSON();
    return json({data:{id:'permission-1',user_id:'child-test',...state.policy}});
   }
   if(p==='/api/admin/users' && request.method()==='POST') {state.createdUser=request.postDataJSON();return json({data:{id:'new-child',...state.createdUser,created_at:new Date().toISOString()}},201);}
   if(p==='/api/admin/rating/movie-1') {
    if(request.method()==='PUT') {if(state.failRating) return json({error:'fixture rating failure'},503);state.rating=request.postDataJSON().level;}
    return json({data:{media_id:'movie-1',level:state.rating}});
   }
   if(p==='/api/admin/metadata/search'&&request.method()==='GET')return json({data:[{id:550,title:'家庭示例电影',original_title:'Family Sample Movie',overview:'一部关于家庭的示例影片。',poster_path:'/poster.jpg',backdrop_path:'/backdrop.jpg',release_date:'2024-05-01',vote_average:7.8,genre_ids:[18],match_score:101},{id:551,title:'家庭示例电影前传',original_title:'Family Sample Prequel',overview:'前传故事。',poster_path:'/poster2.jpg',backdrop_path:'',release_date:'2022-01-01',vote_average:6.5,genre_ids:[18],match_score:64}]});
   if(/^\/api\/media\/[^/]+\/scrape$/.test(p)&&request.method()==='POST'){state.scrapeBody=request.postDataJSON();return json({data:{status:'ok'}});}
   if(/^\/api\/admin\/media\/[^/]+\/metadata$/.test(p)&&request.method()==='PUT'){state.metadataUpdate=request.postDataJSON();return json({data:{id:p.split('/').at(-2)}});}
   if(p==='/api/admin/series/review-show/rating' && request.method()==='PUT') {state.seriesRating=request.postDataJSON().level;return json({count:2});}
   if(p==='/api/auth/status') return json({data:{initialized:true,registration_open:false,invite_required:true}});
   if(p==='/api/admin/invite-codes') {
    if(request.method()==='POST') { const invite={id:'invite-1',code:'family-once',max_uses:1,used_count:0,note:'家庭邀请',expires_at:new Date(Date.now()+86400000).toISOString()};state.invites.push(invite);return json({data:invite},201); }
    return json({data:state.invites});
   }
   if(p==='/api/admin/invite-codes/invite-1' && request.method()==='DELETE') {state.invites=[];return json({message:'revoked'});}
   if(p==='/api/capabilities') return json({data:{schema_version:1,profile:'lite',capabilities:{}}});
   if(p==='/api/health') return json({status:'ok',version:'test',server_name:'Family fixture'});
   if(p==='/api/media/recent/mixed') return json({data:state.empty?[]:items.slice(0,12)});
   if(p==='/api/media/continue') return json({data:state.empty?[]:[{id:'history-1',media_id:movie.id,media:movie,position:state.savedPosition??30,duration:120,completed:false}]});
   if(p==='/api/recommend') return json({data:state.empty?[]:items.slice(0,3).map(i=>({media:i.media,reason:'最近添加',score:1}))});
   if(p==='/api/libraries') {
    if(request.method()==='POST') {state.libraryCreates++;state.libraryBody=request.postDataJSON();return json({data:{id:'created-library',...state.libraryBody,path:state.libraryBody.paths[0],created_at:new Date().toISOString()}},201);}
    return json({data:state.libraryCreates?[{id:'created-library',...state.libraryBody,path:state.libraryBody.paths[0],created_at:new Date().toISOString()}]:state.empty?[]:[{id:'lib-1',name:'家里的影片',type:'movie',media_count:50}]});
   }
   if(p==='/api/libraries/scan-status')return json({data:state.scanPhases||[],failures:state.scanFailures||{}});
   if(p==='/api/libraries/created-library/scan') {state.scans++;return state.failScan?json({error:'fixture scan failure'},503):json({message:'started'});}

   if(p==='/api/media/mixed') return json({data:state.empty?[]:items,total:state.empty?0:50,movie_count:50,series_count:0});
   if(p==='/api/series') return json({data:[],total:0});
   if(p.endsWith('/persons')) return json({data:[{id:'mp-1',media_id:'movie-1',series_id:'',person_id:'person-1',role:'actor',character:'主角',sort_order:1,person:{id:'person-1',name:'演员甲'}},{id:'mp-2',media_id:'movie-1',series_id:'',person_id:'person-2',role:'director',character:'',sort_order:0,person:{id:'person-2',name:'导演乙'}}]});
   if(child && state.revokeMedia && /^\/api\/media\/[^/]+$/.test(p)) return json({error:'content no longer approved'},404);
   if(/^\/api\/media\/[^/]+$/.test(p)) return json({data:{...movie,...state.synopsisMetadata,id:p.split('/').at(-1),...(state.strm ? {file_path:'/media/demo.strm'} : {}),mpaa:state.mpaa||'',tmdb_rating_data:state.tmdbRatingData||'',...(state.episode?{media_type:'episode',series_id:'series-1',series:{id:'series-1',title:'家庭剧场'}}:{})}});
   if(p.endsWith('/enhanced')) return json({data:{tech_specs:null,file_info:null,library:state.includeLibraryInfo?{id:'lib-1',name:'家里的影片',type:'movie',path:'/media',content_mode:'standard',is_private:false}:null,playback_stats:null}});
   if(p.endsWith('/highlights')) return json({data:{items:[],highlights:[],status:'pending'}});
   if(p.endsWith('/tracks')) return json({data:state.episode?{embedded:[{index:0,language:'eng',bitmap:false}],external:[{path:'/subs/family.zh.vtt',filename:'family.zh.vtt',language:'zh'}]}:{embedded:[],external:[]}});
   if(p==='/api/series/series-1/next') return json({data:{...movie,id:'movie-2',media_type:'episode',series_id:'series-1',episode_num:3}});
   if(p==='/api/subtitle/external' || /\/extract\/\d+$/.test(p)) {state.subtitleFetches=(state.subtitleFetches||0)+1;return route.fulfill({contentType:'text/vtt',body:'WEBVTT\n\n00:00:29.000 --> 00:01:30.000\n中文字幕示例\n'});}

   if(p.endsWith('/check')) return json({data:true});
   if(p==='/api/users/me/favorites') {
    const title=state.favoriteTitle || movie.title;
    state.favoriteRequests=(state.favoriteRequests||0)+1;
    if(state.delayFavorites && state.favoriteRequests===1) await new Promise(resolve=>setTimeout(resolve,600));
    return json({data:[{id:'fav-1',media:{...movie,title},media_id:movie.id}],total:1});
   }
   if(p.includes('/users/me/progress/')) {
    if(request.method()==='PUT' && state.progressGate){await state.progressGate;state.savedPosition=request.postDataJSON().position;}
    return json({data:{position:state.savedPosition??30,duration:120,completed:false}});
   }
   if(p==='/api/stream/movie-1/strm-check') return json({data:{media_id:'movie-1',status_code:200,ok:true,response_ms:12}});
   if(/\/stream\/[^/]+\/info$/.test(p)) return json({data:{duration:120,can_direct_play:true,video_codec:'h264',audio_codec:'',file_ext:'.mp4',playback_plan:{method:'direct',url:'/api/stream/movie-1/direct',session_required:false}}});
   if(p.endsWith('/direct')) {
    const range=request.headers()['range'];let start=0,end=video.length-1;
    if(range){const m=range.match(/bytes=(\d+)-(\d*)/);if(m){start=+m[1];if(m[2])end=Math.min(+m[2],end);}}
    return route.fulfill({status:range?206:200,contentType:'video/mp4',headers:{'Accept-Ranges':'bytes',...(range?{'Content-Range':`bytes ${start}-${end}/${video.length}`}:{})},body:video.subarray(start,end+1)});
   }
   if(/\/(poster|backdrop)$/.test(p)) return route.fulfill({contentType:'image/svg+xml',body:svg});
   return json({data:[],total:0});
  });
  const page=await ctx.newPage();const errors=[];page.on('pageerror',e=>{errors.push(e.message);console.error('PAGEERROR',e.message)});
  return {ctx,page,state,errors};
 }
 async function visible(page,text){await page.getByText(text,{exact:true}).first().waitFor({state:'visible',timeout:10000});}
 async function openPersonal(page, name) {
  await page.locator('.nv-my-page').getByRole('button',{name:'设置',exact:true}).click();
  const dialog=page.getByRole('dialog',{name:'设置',exact:true});
  await dialog.getByRole('tab',{name,exact:true}).click();
  return dialog;
 }
 if (process.env.RENAME_PROMPT_ONLY) {
  for (const mobile of [false,true]) {
   const {ctx,page,errors}=await setup({admin:true,mobile});
   const writes=[];
   page.on('request',r=>{if(/\/api\//.test(r.url())&&!['GET','HEAD','OPTIONS'].includes(r.method()))writes.push(r.method()+' '+new URL(r.url()).pathname);});
   if(mobile){
    await page.setViewportSize({width:320,height:700});
    await ctx.addInitScript(()=>Object.defineProperty(navigator,'clipboard',{value:{writeText:()=>Promise.reject(new Error('Clipboard blocked'))}}));
   }else await ctx.grantPermissions(['clipboard-read','clipboard-write'],{origin:base});
   await page.goto(base+'/my');
   if(mobile)await page.getByRole('button',{name:'家人与用户'}).click();
   else await page.locator('.nv-rail-footer-actions').getByRole('button',{name:'设置',exact:true}).click();
   const dialog=page.getByRole('dialog',{name:'设置',exact:true});
   await dialog.getByRole('tab',{name:'AI 提示词',exact:true}).click();
   const panel=dialog.getByRole('tabpanel',{name:'AI 提示词',exact:true});
   const preview=panel.getByRole('textbox',{name:'提示词预览',exact:true});
   const initial=await preview.inputValue();
   assert.equal(await panel.getByRole('radio',{name:'刮削失败，整理文件名',exact:true}).isChecked(),true);
   assert.match(initial,/食神/);
   assert.match(initial,/电影格式/);
   assert.doesNotMatch(initial,/剧集格式/);
   assert.match(initial,/等我明确确认/);
   assert.match(initial,/字幕和 NFO/);
   assert.match(initial,/不移动、不删除、不覆盖/);
   assert.match(initial,/可改名、待确认、不改动/);
   assert.match(initial,/Unicode 规范化后冲突/);
   await panel.getByRole('radio',{name:'同名电影串片，核对 TMDb ID',exact:true}).check();
   assert.ok((await preview.inputValue()).includes('[tmdbid=41343]'));
   assert.match(await preview.inputValue(),/不能编造/);
   await panel.getByRole('radio',{name:'批量整理剧集',exact:true}).check();
   assert.match(await preview.inputValue(),/绝命毒师 S02E03/);
   assert.match(await preview.inputValue(),/S01E03-E04/);
   assert.doesNotMatch(await preview.inputValue(),/电影格式/);
   await panel.getByRole('radio',{name:'只有文件名清单',exact:true}).check();
   const selected=await preview.inputValue();
   assert.match(selected,/不执行改名/);
   assert.match(selected,/无需网盘路径/);
   assert.doesNotMatch(selected,/确认后只执行/);
   await panel.getByRole('button',{name:'复制提示词',exact:true}).click();
   if(mobile){
    await panel.getByText('无法自动复制，已选中提示词，请手动复制。').waitFor();
    assert.ok(await preview.evaluate(el=>el.selectionStart===0&&el.selectionEnd===el.value.length));
   }else{
    await panel.getByText('已复制，可以粘贴给 AI。').waitFor();
    assert.equal(await page.evaluate(()=>navigator.clipboard.readText()),selected);
   }
   assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   assert.deepEqual(writes,[]);
   assert.deepEqual(errors,[]);
   await page.screenshot({path:path.join(outputDir,mobile?'rename-mobile.png':'rename-desktop.png'),animations:'disabled'});
   await page.goto(base+'/admin#rename-prompt');
   await page.getByRole('tab',{name:'AI 提示词',selected:true}).waitFor();
   await ctx.close();
  }
  console.log('PASS: rename prompt in settings, four scenario templates, clipboard success and fallback, mobile layout, and no API writes');
  return;
 }
 if (process.env.SETTINGS_ECOSYSTEM_ONLY) {
  for (const [mobile,theme] of [[false,'light'],[true,'dark']]) {
   const {ctx,page,errors}=await setup({admin:true,mobile});
   if(mobile)await page.setViewportSize({width:320,height:700});
   await ctx.addInitScript(theme=>localStorage.setItem('nowen-theme',JSON.stringify({state:{currentThemeId:theme==='light'?'pure-light':'neon-dark',theme},version:2})),theme);
   await ctx.grantPermissions(['clipboard-read','clipboard-write'],{origin:base});
   await page.goto(base+'/my');
   if(mobile){
    await page.getByRole('button',{name:'家人与用户'}).click();
   }else{
    await page.locator('.nv-rail-footer-actions').getByRole('button',{name:'设置',exact:true}).click();
   }
   const dialog=page.getByRole('dialog',{name:'设置',exact:true});
   const nav=dialog.getByRole('tablist');
   const ecosystem=nav.getByRole('tab',{name:'弄文生态',exact:true});
   await ecosystem.waitFor({state:'attached'});
   assert.deepEqual((await nav.getByRole('tab').allTextContents()).slice(-4).map(x=>x.trim()),['系统诊断','客户端下载','弄文生态','关于']);
   const about=nav.getByRole('tab',{name:'关于',exact:true});
   if(mobile)await about.click();
   else await nav.getByRole('tab',{selected:true}).press('End');
   const aboutPanel=dialog.getByRole('tabpanel',{name:'关于',exact:true});
   await aboutPanel.getByRole('heading',{name:'弄文影视 · Nowen Video',exact:true}).waitFor();
   assert.match(await aboutPanel.locator('code').textContent(),/^v\d+\.\d+\.\d+/);
   assert.equal(await aboutPanel.getByRole('link',{name:'版本记录'}).getAttribute('href'),'https://github.com/cropflre/nowen-video/releases');
   assert.equal(await aboutPanel.getByRole('link',{name:'反馈问题'}).getAttribute('href'),'https://github.com/cropflre/nowen-video/issues');
   assert.ok(await aboutPanel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   const releaseRepo='https://github.com/cropflre/nowen-video';
   const files=['Nowen.Video_1.3.8_aarch64.dmg','Nowen.Video_1.3.8_x64-setup.exe','nowen-video-android-1.3.8.apk','nowen-video-android-1.3.8.aab'];
   let failNext=!mobile;
   await page.route('**/api/admin/client-release',route=>{
    if(failNext){failNext=false;return route.fulfill({status:503,json:{}});}
    return route.fulfill({json:{tag_name:'v1.3.8',assets:[
     ...files.map(name=>({name,state:'uploaded',size:1048576,browser_download_url:releaseRepo+'/releases/download/v1.3.8/'+name})),
     {name:'Nowen.Video_1.3.8_x64.dmg',state:'uploaded',size:1048576,browser_download_url:'https://example.invalid/not-official.dmg'},
    ]}});
   });
   assert.equal(await aboutPanel.getByRole('heading',{name:'客户端下载',exact:true}).count(),0);
   assert.equal(await aboutPanel.getByRole('button',{name:'前往下载',exact:true}).count(),0);
   await nav.getByRole('tab',{name:'客户端下载',exact:true}).click();
   const downloadPanel=dialog.getByRole('tabpanel',{name:'客户端下载',exact:true});
   const github=downloadPanel.getByRole('link',{name:'在 GitHub 查看全部文件'});
   assert.equal(await github.getAttribute('href'),releaseRepo+'/releases/latest');
   if(!mobile){
    await downloadPanel.getByRole('status').getByText('暂时无法获取安装包列表，也可直接打开 GitHub 发布页。').waitFor();
    await downloadPanel.getByRole('button',{name:'重试',exact:true}).click();
   }
   await downloadPanel.getByText('最新正式版 v1.3.8',{exact:true}).waitFor();
   assert.deepEqual((await downloadPanel.locator('h4').allTextContents()).slice().sort(),['Android','Windows','macOS']);
   for(const file of files.slice(0,3)) {
    const row=downloadPanel.getByRole('listitem').filter({hasText:file});
    assert.equal(await row.getByRole('link').getAttribute('href'),releaseRepo+'/releases/download/v1.3.8/'+file);
   }
   assert.equal(await downloadPanel.getByText(/\.aab|x64\.dmg/).count(),0);
   assert.ok(await downloadPanel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   await page.screenshot({path:path.join(outputDir,'downloads-'+theme+'.png'),animations:'disabled'});
   await about.click();
   await aboutPanel.getByRole('heading',{name:'弄文影视 · Nowen Video',exact:true}).waitFor();
   assert.equal(await aboutPanel.getByRole('img',{name:'微信赞赏码'}).isVisible(),false);
   await aboutPanel.getByText('赞赏支持',{exact:true}).click();
   for(const name of ['微信赞赏码','支付宝赞赏码']){
    const qr=aboutPanel.getByRole('img',{name,exact:true});
    await qr.scrollIntoViewIfNeeded();
    await page.waitForFunction(el=>el.complete&&el.naturalWidth>0,await qr.elementHandle());
    const original=aboutPanel.getByRole('link',{name:'查看'+name+'原图',exact:true});
    assert.equal(await original.getAttribute('href'),await qr.getAttribute('src'));
   }
   assert.ok(await aboutPanel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   await page.screenshot({path:path.join(outputDir,'about-'+theme+'.png')});
   await aboutPanel.getByRole('button',{name:'探索弄文生态',exact:true}).click();
   assert.equal(await ecosystem.getAttribute('aria-selected'),'true');
   const panel=dialog.getByRole('tabpanel',{name:'弄文生态',exact:true});
   await panel.getByRole('heading',{name:'弄文生态',exact:true}).waitFor();
   assert.deepEqual(await panel.locator('h4').allTextContents(),['弄文笔记','弄文阅读','弄文书签','NOWEN弄文']);
   for(const [name,href] of [['访问弄文笔记官网','https://nowen.cn/#/note'],['在线体验弄文阅读','https://reader.nowen.cn/'],['打开弄文书签的 GitHub 仓库','https://github.com/cropflre/NOWEN']]){
    const link=panel.getByRole('link',{name,exact:true});
    assert.equal(await link.getAttribute('href'),href);
    assert.equal(await link.getAttribute('target'),'_blank');
   }
   await panel.getByRole('button',{name:'复制小程序名',exact:true}).click();
   await panel.getByRole('status').getByText('已复制').waitFor();
   assert.equal(await page.evaluate(()=>navigator.clipboard.readText()),'NOWEN弄文');
   await page.waitForFunction(()=>document.querySelector('.nv-ecosystem-qr')?.naturalWidth>0);
   assert.equal(await page.locator('html').getAttribute('data-theme'),theme);
   assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   await page.screenshot({path:path.join(outputDir,'ecosystem-'+theme+'.png')});
   await page.goto(base+'/admin#about');
   await page.getByRole('tab',{name:'关于',selected:true}).waitFor();
   await page.goto(base+'/admin#ecosystem');
   await page.getByRole('tab',{name:'弄文生态',selected:true}).waitFor();
   assert.deepEqual(errors,[]);
   await ctx.close();
  }
  const ordinary=await setup();
  await ordinary.page.goto(base+'/admin#ecosystem');
  await ordinary.page.getByRole('tab',{name:'弄文生态',exact:true}).waitFor({state:'hidden'});
  await ordinary.ctx.close();
  console.log('PASS: about, downloads, both support codes and ecosystem in settings modal and direct link, keyboard, desktop light, 320px dark, QR and clipboard, admin only');
  return;
 }
 if (process.env.SEARCH_CHINESE_TITLES_ONLY) {
  for (const mobile of [false,true]) {
   const {ctx,page,errors}=await setup({mobile});
   const queries=[];
   let personReply=false;
   await page.route('**/api/persons/search?**',async route=>{
    await new Promise(resolve=>setTimeout(resolve,1200));
    personReply=true;
    await route.fulfill({json:{data:[{id:'search-person',name:'示例演员'}]}});
   });
   await page.route('**/api/media/mixed?**',route=>{
    const q=new URL(route.request().url()).searchParams;
    queries.push({query:q.get('q'),page:q.get('page'),size:q.get('size'),sort:q.get('sort')});
    const data=q.get('page')==='2' ? [{type:'movie',media:{...movie,id:'page2',title:'第二页示例'}}] : [
      {type:'movie',media:{...movie,title:'夏の旅',orig_title:'Summer Journey / 夏日旅程'}},
      {type:'movie',media:{...movie,id:'movie-2',title:'海辺の宿',orig_title:'Seaside Inn'}},
      {type:'series',series:{id:'search-show',title:'お茶の時間',orig_title:'Tea Time ｜ 午后茶会',poster_path:'fixture.jpg',year:2024,rating:7}},
    ];
    return route.fulfill({json:{data,total:65}});
   });
   await page.goto(base+'/search?q='+encodeURIComponent('旅'));
   for (const [name,href] of [['夏日旅程','/media/movie-1'],['海辺の宿','/media/movie-2'],['午后茶会','/series/search-show']]) {
    await page.locator('.nv-media-card').getByText(name,{exact:true}).waitFor({state:'visible'});
    assert.equal(await page.getByRole('link',{name:'查看 '+name+' 详情',exact:true}).getAttribute('href'),href);
   }
   assert.equal(await page.locator('.nv-media-card').getByText('夏の旅',{exact:true}).count(),0);
   assert.equal(personReply,false,'media should render without waiting for person lookup');
   assert.ok(queries.length > 0 && queries.every(x=>x.query==='旅'&&x.page==='1'&&x.size==='30'&&x.sort==='relevance'));
   await visible(page,'示例演员');
   await page.goto(base+'/search?q='+encodeURIComponent('旅')+'&page=2');
   await visible(page,'第二页示例');
   assert.ok(queries.some(x=>x.page==='2'&&x.size==='30'));
   assert.ok(!queries.some(x=>x.page==='3'));
   assert.deepEqual(errors,[]);
   await ctx.close();
  }
  console.log('PASS: desktop and mobile search use Chinese movie/series aliases and preserve the original when there is no Chinese title');
  return;
 }
 if (process.env.DIRECT_NO_TRANSCODE_ONLY) {
  const {ctx,page,errors}=await setup();
  const fallbacks=[];
  page.on('request',request=>{
   const p=new URL(request.url()).pathname;
   if (/\/stream\/[^/]+\/(?:plan|remux|master\.m3u8)$/.test(p) || p==='/api/playback/sessions') fallbacks.push(p);
  });
  const video=page.locator('video');
  const ready=()=>page.waitForFunction(()=>document.querySelector('video')?.readyState>=2 && document.querySelector('video')?.currentTime>=29);
  async function injectMediaError(code = 3) {
   const current=await video.elementHandle();
   await current.evaluate((el,errorCode)=>{
    Object.defineProperty(el,'error',{configurable:true,value:{code:errorCode,MEDIA_ERR_ABORTED:1,MEDIA_ERR_NETWORK:2,MEDIA_ERR_DECODE:3,MEDIA_ERR_SRC_NOT_SUPPORTED:4}});
    el.dispatchEvent(new Event('error'));
   },code);
   return current;
  }
  await page.goto(base+'/play/movie-1');
  await ready();
  const initialPlans=fallbacks.splice(0);
  assert.ok(initialPlans.every(p=>p.endsWith('/plan')));
  const old=await injectMediaError();
  await page.waitForFunction(el=>!el.isConnected,old);
  await old.dispose();
  await ready();
  assert.match(await video.getAttribute('src'),/\/direct(?:\?|$)/);
  assert.deepEqual(fallbacks,[]);
  await injectMediaError();
  await visible(page,'暂时无法直接播放');
  await visible(page,'未自动转码。可以重试直接播放，或返回片库。');
  await visible(page,'浏览器无法解码这个视频。重试仍失败时，可返回详情页使用已配置的系统播放器（如有此选项）。');
  await page.getByRole('button',{name:'重试直接播放',exact:true}).click();
  await ready();
  assert.match(await video.getAttribute('src'),/\/direct(?:\?|$)/);
  assert.deepEqual(fallbacks,[]);

  let sourceProbes=0;
  await page.route('**/api/stream/movie-1/direct*',route=>{
   if(route.request().headers()['range']==='bytes=0-0'){
    sourceProbes++;
    return route.fulfill({status:404,json:{error:'fixture private source path'}});
   }
   return route.fallback();
  });
  const beforeNetworkError=await injectMediaError(2);
  await page.waitForFunction(el=>!el.isConnected,beforeNetworkError);
  await beforeNetworkError.dispose();
  await ready();
  await (await injectMediaError(4)).dispose();
  await visible(page,'服务器暂时无法读取源文件。请检查文件是否仍在原位置、NAS 或网盘是否在线。');
  assert.equal(sourceProbes,1);
  assert.equal(await page.getByText('fixture private source path').count(),0);
  assert.deepEqual(fallbacks,[]);

  await page.route('**/api/users/me/progress/movie-1',route=>route.request().method()==='GET'
   ? route.fulfill({status:503,json:{error:'fixture history unavailable'}}) : route.fallback());
  await page.goto(base+'/play/movie-1');
  await page.waitForFunction(()=>document.querySelector('video')?.readyState>=2);
  assert.equal(await page.getByText('暂时无法准备这部影片').count(),0);
  assert.deepEqual(errors,[]);
  await ctx.close();
  console.log('PASS: direct decode/network recovery, saved position, one-byte missing-source diagnosis, optional history, and no automatic transcode');
  return;
 }
 if(process.env.SYNOPSIS_ONLY) {
  for(const mobile of [false,true]){
   const {ctx,page,state,errors}=await setup({mobile});
   state.synopsisMetadata={orig_title:'家庭译名／Family Sample Movie | 家庭示例电影',outline:'家庭译名'};
   await page.goto(base+'/media/movie-1');
   await page.locator(mobile ? '#synopsis' : '.nv-detail-hero').getByText('一家人的温暖故事。',{exact:true}).waitFor();
   assert.equal(await page.locator('#synopsis').isVisible(),mobile);
   assert.equal(await page.getByText('剧情摘要',{exact:true}).count(),0);
   state.synopsisMetadata.outline='家庭译名背后的故事从一家人的旅行开始。';
   await page.reload();
   await page.locator('#synopsis').getByText('家庭译名背后的故事从一家人的旅行开始。',{exact:true}).waitFor();
   await page.locator('#synopsis').getByText('剧情摘要',{exact:true}).waitFor();
   await page.locator(mobile ? '#synopsis' : '.nv-detail-hero').getByText('一家人的温暖故事。',{exact:true}).waitFor();
   state.synopsisMetadata.outline='家庭译名';
   state.synopsisMetadata.original_plot='原日文剧情测试。';
   await page.reload();
   await page.locator('#synopsis').getByText('原日文剧情测试。',{exact:true}).waitFor();
   assert.equal(await page.locator('#synopsis').getByText('剧情摘要',{exact:true}).count(),0);
   assert.deepEqual(errors,[]);
   await ctx.close();
  }
  console.log('PASS: duplicate title outline hidden, genuine summary, main plot and original plot retained on desktop and mobile');
  return;
 }
 if(process.env.SUBTITLE_SEARCH_ONLY) {
  for(const player of [false,true]){
   const {ctx,page,errors}=await setup();
   const requests=[];
   let downloads=0;
   await page.route('**/api/subtitle/movie-1/search**', route=>{
    const params=new URL(route.request().url()).searchParams;
    requests.push({query:params.get('query'),title:params.get('title')});
    return route.fulfill({json:{data:params.has('query')
     ? [{id:'title-only',title:'手动候选',file_name:'manual.srt',source:'subtitlecat',language:'zh-CN',match_score:99}]
     : [{id:'release',title:'文件名候选',file_name:'file-release.srt',source:'subtitlecat',language:'zh-CN',auto_eligible:true}]}});
   });
   await page.route('**/api/subtitle/movie-1/download', route=>{downloads++;return route.fulfill({status:500,json:{error:'unexpected'}});});
   if(player){
    await page.goto(base+'/play/movie-1');
    await page.waitForFunction(()=>document.querySelector('video')?.readyState>=2);
    await page.getByTitle('在线字幕搜索',{exact:true}).click();
   }else{
    await page.goto(base+'/media/movie-1');
    await page.getByTitle('搜索字幕',{exact:true}).click();
   }
   await visible(page,'文件名候选');
   await visible(page,'文件版本匹配');
   const input=page.getByRole('textbox',{name:'搜索关键词',exact:true});
   assert.equal(await input.inputValue(),'');
   assert.equal(requests.length,1);
   assert.equal(requests[0].query,null);
   assert.ok(requests[0].title);
   await input.fill('手动关键词');
   await input.press('Enter');
   await visible(page,'手动候选');
   await visible(page,'候选字幕 · 请核对版本');
   assert.deepEqual(requests.at(-1),{query:'手动关键词',title:null});
   await page.getByRole('button',{name:'清空搜索标题',exact:true}).click();
   await visible(page,'文件名候选');
   assert.equal(requests.at(-1).query,null);
   assert.equal(downloads,0);
   assert.deepEqual(errors,[]);
   await ctx.close();
  }
  console.log('PASS: subtitle auto filename route, manual exact keyword, clear restores auto, no automatic download');
  return;
 }
 if(process.env.PLAYER_SPEED_ONLY) {
  for(const [mobile,reduce] of [[false,false],[true,true]]) {
   const {ctx,page,errors}=await setup({mobile});
   if(mobile)await page.setViewportSize({width:320,height:680});
   await page.emulateMedia({reducedMotion:reduce?'reduce':'no-preference'});
   await page.goto(base+'/play/movie-1');
   await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);
   const trigger=page.getByRole('button',{name:'播放速度',exact:true});
   const popup=page.getByRole('group',{name:'播放倍速',exact:true});
   const normal=popup.getByRole('button',{name:'1× 原速',exact:true});
   const actual=()=>page.locator('video').evaluate(video=>video.playbackRate);
   await trigger.click();
   await normal.waitFor();
   assert.equal(await normal.getAttribute('aria-pressed'),'true');
   assert.equal(await popup.getByRole('group',{name:'常用倍速'}).getByRole('button').count(),8);
   assert.equal(await popup.getByRole('button',{name:'8×',exact:true}).count(),0);
   const box=await popup.boundingBox();
   assert.ok(box.x>=0&&box.y>=0&&box.width>=240&&box.width<=282&&box.height<=270,JSON.stringify(box));
   assert.ok(box.x+box.width<=page.viewportSize().width+1);
   assert.ok(await popup.evaluate(el=>{
    const head=el.querySelector('.nv-speed-head').getBoundingClientRect();
    return el.contains(document.elementFromPoint(head.left+head.width/2,head.top+head.height/2));
   }), 'The play button must not overlap the rate display');
   if(reduce){
    assert.equal(await popup.evaluate(el=>getComputedStyle(el).animationName),'none');
    assert.ok((await normal.boundingBox()).height>=44);
   }
   await popup.screenshot({path:path.join(outputDir,mobile?'speed-mobile.png':'speed-desktop.png')});
   const faster=popup.getByRole('button',{name:'加速',exact:true});
   const slower=popup.getByRole('button',{name:'减速',exact:true});
   const reset=popup.getByRole('button',{name:'恢复原速',exact:true});
   await faster.click();
   assert.equal(await actual(),1.25);
   await faster.click();
   assert.equal(await actual(),1.5);
   await slower.click();
   assert.equal(await actual(),1.25);
   assert.equal(await trigger.getAttribute('aria-expanded'),'true');
   await reset.click();
   assert.equal(await actual(),1);
   await normal.press('Shift+Period');
   assert.equal(await actual(),1.25);
   await normal.press('Shift+Comma');
   assert.equal(await actual(),1);
   await normal.dispatchEvent('keydown',{key:'。',code:'Period',bubbles:true});
   assert.equal(await actual(),1.25);
   await normal.dispatchEvent('keydown',{key:'，',code:'Comma',bubbles:true});
   assert.equal(await actual(),1);
   await popup.getByRole('button',{name:'1.5×',exact:true}).click();
   assert.equal(await actual(),1.5);
   assert.equal(await trigger.getAttribute('aria-expanded'),'false');
   await trigger.press('Period');
   assert.equal(await actual(),1.75);
   await trigger.press('Backspace');
   assert.equal(await actual(),1);
   await trigger.press('Enter');
   await popup.getByRole('button',{name:/更多倍速/}).click();
   assert.equal(await popup.getByRole('group',{name:'高速倍速'}).getByRole('button').count(),6);
   await popup.getByRole('button',{name:'8×',exact:true}).click();
   assert.equal(await actual(),8);
   await trigger.press('Enter');
   const fastest=popup.getByRole('button',{name:'8×',exact:true});
   assert.equal(await fastest.getAttribute('aria-pressed'),'true');
   assert.equal(await faster.isDisabled(),true);
   await fastest.press('Escape');
   assert.equal(await trigger.getAttribute('aria-expanded'),'false');
   assert.ok(await trigger.evaluate(el=>document.activeElement===el));
   await trigger.press('Backspace');
   assert.equal(await actual(),1);
   assert.deepEqual(errors,[]);
   await ctx.close();
  }
  console.log('PASS: compact speed panel, 14 rates, real playbackRate, keyboard and reduced motion at desktop and 320px');
  return;
 }
 if(process.env.PLAYER_CHROME_ONLY) {
  for(const [admin,mobile] of [[true,false],[true,true],[false,false]]) {
   const {ctx,page,state,errors}=await setup({admin,mobile});
   await page.goto(base+'/play/movie-1');
   await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);
   assert.equal(await page.getByText('播放信息',{exact:true}).count(),0);
   assert.equal(await page.locator('.nv-player-runtime-status').count(),0);
   await page.getByTestId('player-status-pill').waitFor({state:'visible',timeout:10000});
   assert.equal(await page.getByTestId('player-status-pill').textContent(),'直接播放');
   assert.ok(await page.getByRole('button',{name:'进入全屏',exact:true}).count());
   if(admin&&!mobile){
    await page.goto(base+'/play/movie-1?mode=highlight&start=10&end=30');
    await page.getByRole('button',{name:'退出片段模式',exact:true}).waitFor();
    assert.equal(await page.getByText('播放信息',{exact:true}).count(),0);
   }
   state.strm=true;
   await page.goto(base+'/media/movie-1');
   await page.getByTitle('查看技术信息',{exact:true}).click();
   const tech=page.getByRole('dialog',{name:'技术信息',exact:true});
   await tech.waitFor();
   const diagnostics=tech.getByRole('button',{name:'STRM 诊断',exact:true});
   if(admin){
    await diagnostics.click();
    await tech.getByText('连通正常',{exact:true}).waitFor();
   }else assert.equal(await diagnostics.count(),0);
   assert.deepEqual(errors,[]);
   await ctx.close();
  }
  console.log('PASS: clean player for admin and viewer, mobile, clip mode, and admin-only STRM diagnostics in details');
  return;
 }
 if(process.env.SYSTEM_PLAYER_ONLY) {
  const ticket='ABCDEFGHIJKLMNOPQRSTUVWXYZ';
  const expected=base+'/api/stream/movie-1/player-helper/video?ticket='+ticket;
  {
   const {ctx,page,errors}=await setup();
   page.setDefaultTimeout(10000);
   await page.addInitScript(()=>{
    Object.defineProperty(navigator,'userAgent',{value:'Macintosh'});
    window.localLaunches=[];
    document.addEventListener('click',event=>{
     const a=event.target.closest('a');
     if(!a || !/^(iina|mpv|infuse|vlc):/.test(a.href))return;
     event.preventDefault();
     window.localLaunches.push(a.getAttribute('href'));
    },true);
   });
   await page.route('**/api/stream/movie-1/system-player',route=>route.fulfill({json:{ticket}}));
   await page.goto(base+'/media/movie-1');
   await page.getByRole('button',{name:'更多操作'}).click();
   await page.getByRole('menuitem',{name:'用本地播放器打开'}).click();
   const iina='iina://weblink?url='+encodeURIComponent(expected);
   await page.getByRole('link',{name:'IINA'}).click();
   assert.deepEqual(await page.evaluate(()=>window.localLaunches),[iina]);
   assert.equal(await page.locator('video').count(),0);
   await page.goto(base+'/my');
   const dialog=await openPersonal(page,'播放器');
   assert.equal(await dialog.getByLabel('默认播放器').inputValue(),'web');
   await dialog.getByLabel('默认播放器').selectOption('system');
   await dialog.getByLabel('本地播放器',{exact:true}).selectOption('iina');
   await page.goto(base+'/media/movie-1');
   await page.getByRole('link',{name:'播放 家庭示例电影',exact:true}).click();
   await page.waitForFunction(()=>window.localLaunches.length>0);
   assert.deepEqual(await page.evaluate(()=>window.localLaunches),[iina]);
   await page.getByRole('link',{name:'MPV'}).click();
   assert.deepEqual(await page.evaluate(()=>window.localLaunches),[iina,'mpv://'+expected]);
   assert.deepEqual(errors,[]);
   await ctx.close();
  }
  for(const desktop of [false,true]){
   const {ctx,page,state,errors}=await setup({admin:true});
   page.setDefaultTimeout(10000);
   let tickets=0,launches=0,offline=false;
   if(desktop)await page.addInitScript(()=>{
    window.isTauri=true;
    window.calls=[];
    localStorage.setItem('nowen_server_url',location.origin);
    window.__TAURI_INTERNALS__={transformCallback:()=>1,unregisterCallback:()=>{},invoke:async(cmd,args)=>{
     window.calls.push({cmd,args});
     if(cmd==='open_system_player')return true;
     if(cmd==='get_settings')return {server:{mode:'remote',remote_url:location.origin}};
     return null;
    }};
   });
   await page.route('**/api/stream/movie-1/system-player',route=>{
    tickets++;
    assert.equal(route.request().method(),'POST');
    return route.fulfill({json:{ticket}});
   });
   await page.goto(base+'/my');
   let dialog=await openPersonal(page,'外观与语言');
   await dialog.getByText('浅色',{exact:true}).click();
   await dialog.getByRole('tab',{name:'播放器'}).click();
   const select=dialog.getByLabel('默认播放器');
   assert.equal(await select.inputValue(),desktop?'mpv':'web');
   await select.selectOption('system');
   await page.mouse.move(0,0);
   await dialog.evaluate(el=>Promise.all(el.getAnimations({subtree:true}).filter(a=>a.effect.getTiming().iterations!==Infinity).map(a=>a.finished.catch(()=>{}))));
   await dialog.screenshot({path:path.join(outputDir,desktop?'system-desktop.png':'system-web.png')});
   state.episode=true;
   await page.goto(base+'/play/movie-1');
   await page.getByRole('button',{name:'查看临时链接'}).waitFor();
   await page.screenshot({path:path.join(outputDir,desktop?'native-play.png':'native-manual.png')});
   await page.getByRole('button',{name:'查看临时链接'}).click();
   assert.equal(await page.locator('input[readonly]').inputValue(),expected);
   assert.equal(tickets,1);
   assert.equal(await page.locator('video').count(),0);
   if(desktop){
    await visible(page,'已请求系统播放器打开影片。');
    const calls=await page.evaluate(()=>window.calls);
    assert.deepEqual(calls.filter(c=>c.cmd==='open_system_player').map(c=>c.args.url),[expected]);
    assert(!calls.some(c=>c.cmd==='player_start'));
   }else{
    const [download]=await Promise.all([page.waitForEvent('download'),page.getByRole('button',{name:'下载播放列表'}).click()]);
    assert.equal(fs.readFileSync(await download.path(),'utf8'),'#EXTM3U\n'+expected+'\n');
   }
   await page.getByRole('button',{name:'用网页播放'}).click();
   await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);
   await page.goto(base+'/play/movie-1?mode=highlight&start=1&end=8');
   await page.locator('video').first().waitFor({state:'attached'});
   assert.equal(tickets,1);
   if(!desktop){
    state.episode=false;
    const code='ABCDEFGHIJKLMNOP';
    await page.route('**/api/player-helper/status',route=>{
     assert.equal(route.request().postDataJSON().code,code);
     return route.fulfill({json:{online:true}});
    });
    await page.route('**/api/stream/movie-1/player-helper',route=>{
     assert.deepEqual(route.request().postDataJSON(),{player:'system',language:'auto',code});
     launches++;
     return offline?route.fulfill({status:409,json:{code:'offline'}}):route.fulfill({json:{started:true}});
    });
    await page.goto(base+'/my');
    dialog=await openPersonal(page,'播放器');
    await dialog.getByLabel('16 位配对码').fill(code.toLowerCase());
    await dialog.getByRole('button',{name:'配对',exact:true}).click();
    await dialog.getByRole('button',{name:'取消配对'}).waitFor();
    await page.goto(base+'/play/movie-1');
    await visible(page,'已请求系统播放器打开影片。');
    assert.equal(launches,1);
    assert.equal(tickets,1);
    offline=true;
    await page.getByRole('button',{name:'重新打开'}).click();
    await page.getByRole('button',{name:'下载播放列表'}).waitFor();
    assert.equal(tickets,2);
   }
   assert.deepEqual(errors,[]);
   await ctx.close();
  }
  for(const child of [false,true]){
   const {ctx,page}=await setup({mobile:true,child});
   await page.addInitScript(()=>{
    localStorage.setItem('nowen-player-prefs:viewer',JSON.stringify({defaultPlayer:'system'}));
    Object.defineProperty(navigator,'userAgent',{value:'Android'});
   });
   await page.goto(base+'/my');
   const dialog=await openPersonal(page,'播放器');
   assert.equal(await dialog.getByLabel('默认播放器').inputValue(),child?'web':'system');
   if(child){
    assert.equal(await dialog.locator('option[value="system"]').count(),0);
   }else{
    await dialog.getByLabel('16 位配对码').scrollIntoViewIfNeeded();
    assert(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    await page.route('**/api/stream/movie-1/system-player',route=>route.fulfill({json:{ticket}}));
    await page.goto(base+'/play/movie-1');
    const intent=await page.getByRole('link',{name:'系统原生播放器'}).getAttribute('href');
    assert(intent.startsWith(expected.replace('http:','intent:')+'#Intent;scheme=http;'));
    assert(!intent.includes('fixture-token'));
   }
   await ctx.close();
  }
  console.log('System player, desktop IPC, playlist, helper, highlights, mobile, child restrictions and web fallback OK');
  return;
 }
 if(process.env.MPV_SETTINGS_ONLY) {
  const {ctx,page,state,errors}=await setup({admin:true});
  page.setDefaultTimeout(10000);
  state.episode=true;
  await page.addInitScript(()=>{
   window.isTauri=true;
   window.playerCalls=[];
   localStorage.setItem('nowen_server_url',location.origin);
   window.__TAURI_INTERNALS__={
    transformCallback:()=>1, unregisterCallback:()=>{},
    invoke:async(cmd,args)=>{
     window.playerCalls.push({cmd,args});
     if(cmd==='player_available')return true;
     if(cmd==='player_start')return {session_id:args.sessionId};
     if(cmd==='player_video_info')return {volume:45,duration:120,position:1,paused:false,mute:false};
     if(cmd==='player_media_info')return {tracks:[],chapters:[],current_chapter:-1};
     if(cmd==='get_settings')return {server:{mode:'remote',remote_url:location.origin}};
     return null;
    }
   };
  });
  await page.goto(base+'/my');
  const dialog=await openPersonal(page,'外观与语言');
  await dialog.getByText('浅色',{exact:true}).click();
  await dialog.getByRole('tab',{name:'播放器'}).click();
  await dialog.getByLabel('播放时自动下载字幕').check();
  await dialog.getByLabel('优先语言').waitFor();
  await page.mouse.move(0,0);
  await dialog.evaluate(el=>Promise.all(el.getAnimations({subtree:true}).filter(a=>a.effect.getTiming().iterations!==Infinity).map(a=>a.finished.catch(()=>{}))));
  await dialog.screenshot({path:path.join(outputDir,'mpv-basic.png')});
  await dialog.getByRole('button',{name:'MPV 播放器',exact:true}).click();
  await dialog.getByLabel('播放时窗口置顶').check();
  await dialog.getByLabel('播放时自动全屏').uncheck();
  await dialog.getByLabel('从上次结束位置播放').uncheck();
  await dialog.getByLabel('初始音量').fill('45');
  await dialog.screenshot({path:path.join(outputDir,'mpv.png')});
  await page.goto(base+'/play/movie-1');
  await page.waitForFunction(()=>window.playerCalls.some(c=>c.cmd==='player_command'&&c.args.command==='sub-add'));
  const calls=await page.evaluate(()=>window.playerCalls);
  assert.equal(calls.find(c=>c.cmd==='player_start').args.options.start_time,0);
  assert(calls.some(c=>c.cmd==='player_set_property'&&c.args.name==='volume'&&c.args.value==='45'));
  assert(calls.some(c=>c.cmd==='window_set_always_on_top'&&c.args.enabled));
  assert(!calls.some(c=>c.cmd==='window_set_fullscreen'&&c.args.fullscreen));
  await page.goto(base+'/my');
  const player=await openPersonal(page,'播放器');
  await player.getByLabel('默认播放器').selectOption('web');
  await page.goto(base+'/play/movie-1');
  await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);
  assert(!await page.evaluate(()=>window.playerCalls.some(c=>c.cmd==='player_start')));
  assert.deepEqual(errors,[]);
  await ctx.close();
  console.log('Desktop bridge and web player selection OK');
  return;
 }
 if(process.env.PLAYER_SETTINGS_ONLY) {
  const {ctx,page,state,errors}=await setup({admin:true});
  page.setDefaultTimeout(10000);
  let searches=0,downloads=0;
  await page.route('**/api/subtitle/movie-1/search**', route=>{
   searches++;
   assert.equal(new URL(route.request().url()).searchParams.get('language'),'zh-TW,zh-CN');
   return route.fulfill({json:{data:[
    {id:'simplified',source:'subtitlecat',language:'zh-CN',match_score:60,auto_eligible:true},
    {id:'traditional',source:'subtitlecat',language:'zh-TW',match_score:55,auto_eligible:true},
   ]}});
  });
  await page.route('**/api/subtitle/movie-1/download', route=>{
   downloads++;
   assert.deepEqual(route.request().postDataJSON(),{file_id:'traditional',automatic:true});
   return route.fulfill({json:{data:{file_path:'/subs/test.cht.srt',file_name:'test.cht.srt',language:'zh-TW',format:'srt'}}});
  });
  await page.goto(base+'/my');
  const dialog=await openPersonal(page,'播放器');
  const button=name=>dialog.getByRole('button',{name,exact:true});
  const toggle=name=>dialog.getByRole('switch',{name,exact:true});
  assert.equal(await toggle('播放时自动下载字幕').isChecked(),false);
  await toggle('播放时自动下载字幕').check();
  await dialog.getByLabel('优先语言').selectOption('zh-TW');
  await dialog.getByRole('group',{name:'播放器'}).getByText('网页播放器').click();
  await toggle('从上次结束位置播放').uncheck();
  await toggle('启动时显示快捷键提示').check();
  await toggle('在控制栏显示播放方式').uncheck();
  await dialog.getByLabel('初始音量').fill('35');
  await button('快捷键').click();
  await dialog.getByLabel('快进和快退间隔').selectOption('30');
  await button('快进').click();
  await page.keyboard.press('m');
  await dialog.getByRole('alert').waitFor();
  await page.keyboard.press('x');
  await dialog.getByText('X',{exact:true}).waitFor();
  await page.screenshot({path:path.join(outputDir,'keys.png')});
  await page.goto(base+'/play/movie-1');
  await page.waitForFunction(()=>document.querySelector('video')?.currentTime>0);
  const video=page.locator('video');
  assert(await video.evaluate(v=>v.currentTime<10&&v.volume===0.35));
  await page.locator('kbd').getByText('X',{exact:true}).waitFor();
  assert.equal(await page.getByTestId('player-status-pill').count(),0);
  await page.keyboard.press('ArrowRight');
  assert(await video.evaluate(v=>v.currentTime<10));
  await page.keyboard.press('x');
  await visible(page,'中文字幕示例');
  assert.equal(searches,1);assert.equal(downloads,1);
  await page.goto(base+'/play/movie-1?start=42');
  await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=42);
  assert(await video.evaluate(v=>v.currentTime<50));
  state.episode=true;
  const count=searches;
  await page.goto(base+'/play/movie-1?start=33');
  await visible(page,'中文字幕示例');
  assert.equal(searches,count);
  state.episode=false;
  state.preferences.subtitle_language='off';
  await page.goto(base+'/my');
  const offDialog=await openPersonal(page,'播放器');
  assert.equal(await offDialog.getByLabel('播放时自动下载字幕').isDisabled(),true);
  await page.goto(base+'/play/movie-1');
  await page.waitForFunction(()=>document.querySelector('video')?.currentTime>0.5);
  assert.equal(searches,count);
  assert.deepEqual(errors,[]);
  await ctx.close();
  console.log('Player settings, keyboard, volume, resume, explicit start and subtitle download OK');
  return;
 }
 if(process.env.FAMILY_SETTINGS_ONLY) {
  for(const [width,height,admin,child] of [[1324,880,true,false],[390,844,false,false],[320,720,false,true],[390,844,true,false]]){
   const {ctx,page,errors,state}=await setup({mobile:width<700,admin,child});
   page.setDefaultTimeout(8000);
   await page.setViewportSize({width,height});
   const requests=[];
   page.on('request',req=>{if(new URL(req.url()).pathname.startsWith('/api/admin/'))requests.push(req.url())});
   await page.goto(base+'/my');
   await visible(page,'我的内容');
   assert.equal(await page.getByRole('switch').count(),0);
   assert.equal(await page.getByRole('link',{name:'授权新设备'}).count(),0);
   await page.screenshot({path:path.join(outputDir,'my-'+width+'.png')});
   const dialog=await openPersonal(page,'账号与安全');
   assert.equal(await dialog.getByRole('button',{name:'系统管理'}).count(),admin?1:0);
   const capturePanel=async(name)=>{
    await dialog.evaluate(el=>Promise.all(el.getAnimations({subtree:true}).filter(a=>a.effect.getTiming().iterations!==Infinity).map(a=>a.finished.catch(()=>{}))));
    await page.screenshot({path:path.join(outputDir,name+'-'+width+'.png')});
   };
   await capturePanel('account');
   await dialog.getByText('修改用户名',{exact:true}).click();
   await dialog.getByLabel('用户名',{exact:true}).waitFor();
   await dialog.getByText('修改密码',{exact:true}).click();
   await dialog.locator('#profile-current-password').waitFor();
   await dialog.getByRole('tab',{name:'账号与安全'}).press('ArrowRight');
   await dialog.getByRole('tab',{name:'播放器',selected:true}).waitFor();
   const autoplay=dialog.getByRole('switch',{name:'自动播放下一集'});
   assert.equal(await autoplay.isDisabled(),child);
   assert.equal(await dialog.getByLabel('播放时自动下载字幕').count(),child?0:1);
   await capturePanel('viewing');
   if(!child) await autoplay.uncheck();
   await dialog.getByLabel('默认字幕').selectOption('ja');
   await page.waitForFunction(()=>document.querySelector('[aria-busy="false"] select:not(:disabled)'));
   assert.equal(state.preferences.subtitle_language,'ja');
   await dialog.getByRole('tab',{name:'外观与语言'}).click();
   await dialog.getByText('浅色',{exact:true}).click();
   await page.waitForFunction(()=>document.documentElement.dataset.theme==='light');
   await dialog.getByText('English',{exact:false}).first().click();
   await page.waitForFunction(()=>document.documentElement.lang==='en-US');
   await page.getByRole('dialog',{name:'Settings'}).getByText('简体中文',{exact:false}).first().click();
   await dialog.getByRole('switch',{name:'大字模式'}).check();
   await page.waitForFunction(()=>document.documentElement.dataset.largeText==='true');
   assert(await dialog.getByRole('tabpanel').evaluate(el=>el.scrollWidth<=el.clientWidth));
   await capturePanel('appearance');
   await dialog.getByRole('tab',{name:'登录设备'}).click();
   await visible(page,'客厅设备');
   await capturePanel('devices');
   await dialog.getByRole('button',{name:'退出 客厅设备'}).click();
   await page.getByRole('button',{name:'取消',exact:true}).click();
   assert.equal(state.deletedDevice,undefined);
   if(!admin) assert.deepEqual(requests,[]);
   await dialog.getByRole('button',{name:'退出 客厅设备'}).click();
   await page.getByRole('button',{name:'确认退出',exact:true}).click();
   await visible(page,'设备已退出');
   assert.equal(state.deletedDevice,'device-living');
   assert.equal(state.devices.length,1);
   if(admin) {
    await dialog.getByRole('button',{name:'系统管理'}).click();
    await dialog.getByRole('tab',{name:/影片库/}).waitFor();
    await dialog.getByRole('button',{name:'个人设置'}).click();
    await dialog.getByRole('tab',{name:'登录设备'}).click();
   }
   await dialog.getByRole('link',{name:'授权新设备'}).click();
   await page.waitForURL(base+'/pair');
   await page.goBack();
   await visible(page,'我的内容');
   assert.equal(await dialog.count(),0);
   await page.goto(base+'/profile');
   await page.waitForURL(base+'/my');
   await dialog.getByRole('tab',{name:'账号与安全',selected:true}).waitFor();
   assert.deepEqual(errors,[]);
   await ctx.close();
   console.log('Settings OK',{width,admin,child});
  }
  return;
 }
 const librarySource=await (await fetch(base+'/src/components/LibraryManager.tsx')).text();
 const mainSource=await (await fetch(base+'/src/main.tsx')).text();
 const appSource=await (await fetch(base+'/src/App.tsx')).text();
 const modulePath=(source,pattern)=>{const match=source.match(pattern);if(!match)throw new Error('Missing transformed test module');return match[1]};
 const toastURL=modulePath(librarySource,/from "([^"]*\/Toast\.tsx[^"]*)"/);
 const dialogURL=modulePath(librarySource,/from "([^"]*\/Dialog\.tsx[^"]*)"/);
 const reactURL=modulePath(librarySource,/from "([^"]*\/react\.js[^"]*)"/);
 const reactDOMURL=modulePath(mainSource,/from "([^"]*react-dom_client\.js[^"]*)"/);
 const authURL=modulePath(appSource,/from "([^"]*\/stores\/auth\.ts[^"]*)"/);
 let env,page;
 if(!process.env.FAMILY_CHILDREN_ONLY&&!process.env.FAMILY_DEVICES_ONLY){
 env=await setup({admin:true});page=env.page;
 let finishProgress;
 env.state.progressGate=new Promise(resolve=>{finishProgress=resolve});
 await page.goto(base);
 await visible(page,'继续观看');
 const progressWrite=page.waitForRequest(request=>request.method()==='PUT'&&request.url().includes('/users/me/progress/movie-1'));
 await page.getByRole('link',{name:'继续播放 家庭示例电影',exact:true}).click();
 await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=35);
 await progressWrite;
 await page.goBack();
 await visible(page,'继续观看');
 await page.evaluate(()=>{
  window.homeShowedEmpty=false;
  const observer=new MutationObserver(()=>{
   if(document.querySelector('.nv-home-page')?.textContent.includes('还没有可看的影片')) window.homeShowedEmpty=true;
  });
  observer.observe(document.body,{subtree:true,childList:true,characterData:true});
 });
 const progressSaved=page.waitForResponse(response=>response.request().method()==='PUT'&&response.url().includes('/users/me/progress/movie-1'));
 finishProgress();
 await progressSaved;
 try {
  await page.waitForFunction(()=>Number(document.querySelector('.nv-home-compact-shelf .nv-media-card-progress')?.getAttribute('aria-valuenow'))>=29, null, {timeout:10000});
 } finally {
  assert.equal(await page.evaluate(()=>window.homeShowedEmpty),false,'late playback progress reported an empty home');
 }
 assert.deepEqual(env.errors,[]);await env.ctx.close();
 checks.push('home keeps its films visible and refreshes watch progress after the player closes');
 }
 if(!process.env.FAMILY_CHILDREN_ONLY&&!process.env.FAMILY_DEVICES_ONLY&&!process.env.FAMILY_HOME_RETURN_ONLY){
 env=await setup();page=env.page;
 await page.goto(base);await visible(page,'继续观看');
 assert.deepEqual(await page.locator('.nv-rail-section-links .nv-rail-label').allTextContents(),['首页','找片','片库','想看','我的']);
 const contrast = await page.evaluate(() => {
  const parse = (value) => { const hex = value.match(/#([0-9a-f]{6})/i); if (hex) return { rgb: [0, 2, 4].map((i) => parseInt(hex[1].slice(i, i + 2), 16)), alpha: 1 }; const m = value.match(/rgba?\(([^)]+)\)/); const parts = m[1].split(',').map(Number); return { rgb: parts.slice(0, 3), alpha: parts.length > 3 ? parts[3] : 1 }; };
  const luminance = (rgb) => { const linear = rgb.map((c) => { const s = c / 255; return s <= 0.04045 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4); }); return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]; };
  const root = document.documentElement; const originalTheme = root.getAttribute('data-theme') || 'dark'; const out = {};
  for (const theme of ['dark', 'light']) {
   root.setAttribute('data-theme', theme);
   const cs = getComputedStyle(root); const canvas = parse(cs.getPropertyValue('--nv-bg-canvas')).rgb; out[theme] = {};
   for (const name of ['--nv-text-tertiary', '--nv-text-secondary']) {
    const fg = parse(cs.getPropertyValue(name));
    const blended = fg.rgb.map((v, i) => fg.alpha * v + (1 - fg.alpha) * canvas[i]);
    const l1 = luminance(blended), l2 = luminance(canvas);
    out[theme][name] = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
   }
  }
  root.setAttribute('data-theme', originalTheme); return out;
 });
 assert(contrast.dark['--nv-text-tertiary'] >= 4.5 && contrast.light['--nv-text-tertiary'] >= 4.5, `tertiary contrast below AA: ${JSON.stringify(contrast)}`);
 assert(contrast.dark['--nv-text-secondary'] >= 4.5 && contrast.light['--nv-text-secondary'] >= 4.5, `secondary contrast below AA: ${JSON.stringify(contrast)}`);
 checks.push('tertiary and secondary text meet WCAG AA 4.5:1 on canvas in dark and light themes');
 const continueBox=await page.getByText('继续观看',{exact:true}).first().boundingBox();const heroBox=await page.locator('.nv-hero-carousel').boundingBox();assert(continueBox.y<heroBox.y);
 assert.equal(await page.locator('.nv-home-library-section').count(),1);
 assert.equal(await page.locator('.nv-home-library-tile').count(),0);
 assert.equal(await page.getByRole('link',{name:'查看全部片库'}).getAttribute('href'),'/library');
 assert.equal(await page.locator('.nv-home-compact-shelf .nv-media-card-rating').first().textContent(),'7+');
 assert.equal(await page.locator('.nv-home-compact-shelf .nv-media-card-progress').first().getAttribute('aria-valuenow'),'25');
 await page.screenshot({path:path.join(outputDir, 'desktop.png'),fullPage:true});
 const firstTitle=await page.locator('.nv-hero-carousel').getAttribute('aria-label');
 assert.equal(await page.locator('.nv-hero-carousel .nv-hero-content-eyebrow').first().textContent(),'最近添加');
 await page.waitForTimeout(7500);
 const advancedTitle=await page.locator('.nv-hero-carousel').getAttribute('aria-label');
 assert.notEqual(advancedTitle,firstTitle);
 await page.locator('.nv-hero-carousel').hover();
 await page.waitForTimeout(6500);
 assert.equal(await page.locator('.nv-hero-carousel').getAttribute('aria-label'),advancedTitle);
 await page.getByRole('button',{name:'第 3 张',exact:true}).click();
 assert((await page.locator('.nv-hero-carousel').getAttribute('aria-label')).includes('家庭影片 3'));
 await page.getByRole('textbox',{name:'搜索片名'}).fill('家庭');await page.keyboard.press('ArrowLeft');assert((await page.locator('.nv-hero-carousel').getAttribute('aria-label')).includes('家庭影片 3'));
 checks.push('desktop navigation, resume-first layout, home library tiles, card rating badge and watch progress, hero reason pill, auto-advancing recommendations that pause on hover, keyboard-operable dots, search arrow keys');
 await page.getByRole('button',{name:'帮我选一部',exact:true}).click();const chooser=page.getByRole('dialog',{name:'试试这一部'});await chooser.waitFor();assert(!page.url().includes('/play/'));assert.equal(await page.locator('video').count(),0);
 const choice=await chooser.locator('h2').last().textContent();await chooser.getByRole('button',{name:'换一部',exact:true}).click();assert.notEqual(await chooser.locator('h2').last().textContent(),choice);
 await page.keyboard.press('Escape');assert(await page.getByRole('button',{name:'帮我选一部',exact:true}).evaluate(e=>e===document.activeElement));checks.push('pick-one suggests without autoplay, changes candidates, and restores keyboard focus');

 await page.getByRole('link',{name:'继续播放 家庭示例电影',exact:true}).click();
 await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);assert((await page.locator('video').evaluate(v=>v.currentTime))<40);
 assert.equal(await page.getByText('播放信息',{exact:true}).count(),0);
 checks.push('real MP4 resumes saved position; viewer sees no playback diagnostics');
 await page.getByTestId('player-status-pill').waitFor({state:'visible',timeout:10000});
 assert.equal(await page.getByTestId('player-status-pill').textContent(),'直接播放');
 checks.push('playback status pill is visible to every viewer with a plain-language mode');
 async function failVideo() {
  await page.locator('video').evaluate(v=>{
   Object.defineProperty(v,'error',{configurable:true,value:{code:2,MEDIA_ERR_NETWORK:2,MEDIA_ERR_ABORTED:1,MEDIA_ERR_DECODE:3,MEDIA_ERR_SRC_NOT_SUPPORTED:4,message:'fixture network failure'}});
   v.dispatchEvent(new Event('error'));
  });
 }
 await failVideo();await page.waitForFunction(()=>{const v=document.querySelector('video');return v&&v.readyState>=2&&!v.error&&v.currentTime>=30});
 await failVideo();await visible(page,'暂时无法直接播放');
 await page.waitForTimeout(800);await visible(page,'暂时无法直接播放');
 await page.getByRole('button',{name:'重试直接播放',exact:true}).click();await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);
 await failVideo();await page.waitForFunction(()=>{const v=document.querySelector('video');return v&&v.readyState>=2&&!v.error&&v.currentTime>=30});
 checks.push('network auto-retry is bounded, preserves position, and works again after manual retry');

 await page.goto(base+'/play/movie-1?start=0');await page.waitForFunction(()=>document.querySelector('video')?.readyState>=2);assert((await page.locator('video').evaluate(v=>v.currentTime))<5);
 checks.push('explicit restart begins at zero');
 await page.goto(base+'/media/movie-1');await page.getByRole('link',{name:'继续播放 家庭示例电影'}).waitFor();
 const playLink=page.getByRole('link',{name:'继续播放 家庭示例电影',exact:true});assert(await playLink.isVisible());const playBox=await playLink.boundingBox();assert(playBox&&playBox.height>=44,'hero play button is below 44px tall');
 assert.equal(await page.getByText('一家人的温暖故事。',{exact:true}).filter({visible:true}).count(),1);
 assert.equal(await page.locator('.nv-media-hero-meta').getByText('2 分钟',{exact:true}).count(),1);
 assert.equal(await page.locator('#details').getByText('2 分钟',{exact:true}).count(),1);
 assert.equal(await page.locator('.nv-media-hero-meta').getByText('h264',{exact:true}).count(),0);
 assert.equal(await page.getByText('已看 25%',{exact:true}).count(),1);
 checks.push('detail hero play link is visible at desktop width and 44px tall, synopsis appears once, hero and detail durations agree, codec left the hero, status strip shows 25% watched');
 assert.equal(await page.getByRole('tab').count(),0);
 assert.equal(await page.locator('#synopsis:visible').count(),0);
 assert.equal(await page.evaluate(()=>{const ids=['#details','#cast','#recommendations'];const els=ids.map((id)=>document.querySelector(id));if(els.some((el)=>!el))return false;return els.every((el,i,arr)=>i===0||(arr[i-1].compareDocumentPosition(el)&Node.DOCUMENT_POSITION_FOLLOWING)!==0);}),true);
 assert.equal(await page.getByText('演员甲',{exact:true}).count(),1);
 await page.getByRole('button',{name:'无字幕',exact:true}).waitFor();
 await page.getByTitle('搜索字幕',{exact:true}).click();await visible(page,'在线字幕搜索');
 await page.getByRole('button',{name:'关闭在线字幕搜索',exact:true}).click();
 await page.getByRole('button',{name:'更多操作'}).click();await visible(page,'从头播放');checks.push('detail is a single scrolling page with no tabs: details, cast and recommendations in order, the actor appears once, subtitle status opens search, and a restart action');await page.keyboard.press('Escape');await page.screenshot({path:path.join(outputDir, 'detail.png'),fullPage:true});
 await page.goto(base+'/favorites');await visible(page,'家庭示例电影');checks.push('existing favorite appears in watchlist');
 env.state.failInfo=true;await page.goto(base+'/play/movie-1');await visible(page,'暂时无法准备这部影片');assert(page.url().includes('/play/movie-1'));
 env.state.failInfo=false;await page.getByRole('button',{name:'重试',exact:true}).click();await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);checks.push('playback setup failure stays in place and retries successfully');
 assert.deepEqual(env.errors,[]);await env.ctx.close();
 env=await setup({empty:true});page=env.page;await page.goto(base);await visible(page,'还没有可看的影片');assert.equal(await page.getByRole('button',{name:'添加影片文件夹',exact:true}).count(),0);checks.push('empty viewer home does not direct users to admin');await env.ctx.close();
 env=await setup({admin:true,empty:true});page=env.page;await page.goto(base);await page.getByRole('button',{name:'添加影片文件夹',exact:true}).click();await page.getByRole('dialog').getByRole('tab',{name:/影片库/,selected:true}).waitFor();checks.push('empty admin home points to the actual library settings tab');await env.ctx.close();
 env=await setup({failHome:true});page=env.page;await page.goto(base);await visible(page,'暂时无法加载影片');assert.equal(await page.getByText('还没有可看的影片',{exact:true}).count(),0);env.state.failHome=false;await page.getByRole('button',{name:'重试',exact:true}).last().click();await visible(page,'继续观看');checks.push('home network failure is distinct from empty content and can recover');await env.ctx.close();
 env=await setup({failBrowse:true});page=env.page;await page.goto(base+'/browse');await visible(page,'暂时无法加载影片');env.state.failBrowse=false;await page.getByRole('button',{name:'重试',exact:true}).click();await page.locator('.nv-media-card').first().waitFor();checks.push('browse request failure has a working retry instead of infinite skeleton');await env.ctx.close();
 env=await setup({mobile:true});page=env.page;await page.goto(base);await visible(page,'继续观看');assert.deepEqual(await page.locator('.nv-mobile-nav-label').allTextContents(),['首页','找片','片库','搜索','想看','我的']);await page.getByRole('link',{name:'搜索',exact:true}).click();await page.waitForURL(base+'/search');await page.getByRole('searchbox',{name:'搜索媒体库'}).waitFor();await page.waitForFunction(()=>document.querySelector('.nv-mobile-nav-item.active .nv-mobile-nav-label')?.textContent==='搜索');assert.deepEqual(await page.locator('.nv-mobile-nav-item.active .nv-mobile-nav-label').allTextContents(),['搜索']);await page.goto(base);await visible(page,'继续观看');
 await page.screenshot({path:path.join(outputDir, 'mobile.png'),fullPage:true});
 assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 await page.goto(base+'/browse');await page.locator('.nv-media-card').first().waitFor();assert.equal(await page.locator('.nv-media-card-play').first().evaluate(e=>getComputedStyle(e).opacity),'1');
 await page.locator('#main-scroll-container').evaluate(e=>e.scrollTop=700);await page.waitForTimeout(200);
 const before=await page.locator('#main-scroll-container').evaluate(e=>e.scrollTop);
 await page.locator('.nv-media-card-play').nth(8).click();await page.waitForFunction(()=>document.querySelector('video')?.readyState>=2);await page.goBack();await page.locator('.nv-media-card').first().waitFor();
 await page.waitForTimeout(300);const after=await page.locator('#main-scroll-container').evaluate(e=>e.scrollTop);assert(after>0,`scroll restore lost position: ${before} -> ${after}`);
 for (const [width, height] of [[320,568],[360,640],[390,844],[430,932],[844,390],[932,430]]) {
  await page.setViewportSize({width,height});
  const layout = await page.locator('#main-scroll-container').evaluate(main => {
   const nav = document.querySelector('.nv-mobile-nav');
   const container = main.querySelector(':scope > .nv-page-container');
   main.scrollTop = main.scrollHeight;
   const contentBottom = container.getBoundingClientRect().bottom - parseFloat(getComputedStyle(container).paddingBottom);
   return {
    fits: document.documentElement.scrollWidth <= innerWidth && main.scrollWidth <= main.clientWidth + 1,
    navFits: nav.offsetHeight > 0 && [...nav.querySelectorAll('a')].every(item => item.offsetWidth >= 44 && item.offsetHeight >= 44),
    contentClearsNav: contentBottom <= nav.getBoundingClientRect().top + 1,
   };
  });
  assert.deepEqual(layout,{fits:true,navFits:true,contentClearsNav:true},`browse layout at ${width}×${height}`);
 }
 assert.deepEqual(env.errors,[]);checks.push('mobile and landscape navigation, no content overflow, visible touch playback and return scroll restore');await env.ctx.close();
 env=await setup({mobile:true});page=env.page;await page.goto(base+'/my');await openPersonal(page,'外观与语言');await page.getByRole('switch',{name:'大字模式',exact:true}).waitFor();
 env.state.failPreferences=true;await page.getByRole('switch',{name:'大字模式',exact:true}).click();await visible(page,'偏好未能保存，请重试');assert.equal(env.state.preferences.large_text,false);assert.equal(await page.getByRole('switch',{name:'大字模式',exact:true}).isChecked(),false);env.state.failPreferences=false;
 await page.getByRole('switch',{name:'大字模式',exact:true}).check();await page.waitForFunction(()=>document.documentElement.dataset.largeText==='true');assert.equal(env.state.preferences.large_text,true);
 await page.reload();await page.waitForFunction(()=>document.documentElement.dataset.largeText==='true');
 await openPersonal(page,'播放器');await page.getByRole('switch',{name:'自动播放下一集',exact:true}).uncheck();await page.waitForFunction(()=>!document.querySelector('[aria-label="自动播放下一集"]').checked);assert.equal(env.state.preferences.auto_play_next,false);
 await page.getByRole('combobox',{name:'默认字幕',exact:true}).selectOption('off');await page.waitForTimeout(100);assert.equal(env.state.preferences.subtitle_language,'off');
 await page.setViewportSize({width:320,height:720});assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));await page.screenshot({path:path.join(outputDir,'large-text.png'),fullPage:true});assert.deepEqual(env.errors,[]);checks.push('large text, subtitle and autoplay preferences persist at 320px; failed saves restore the previous state');
 await page.setViewportSize({width:390,height:844});
 for (const [url, marker] of [[base, '继续观看'], [base+'/media/movie-1', '影片详情'], [base+'/my', '我的内容']]) { await page.goto(url); await visible(page, marker); assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth), `large-text overflow at 390px on ${url}`); }
 await page.screenshot({path:path.join(outputDir,'large-text-390.png'),fullPage:true});checks.push('large text at 390px has no horizontal overflow on home, detail and my pages');
 env.state.episode=true;await page.goto(base+'/play/movie-1');await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);await page.waitForTimeout(150);assert.equal(env.state.subtitleFetches||0,0);
 await page.locator('video').evaluate(v=>v.dispatchEvent(new Event('ended')));await page.waitForTimeout(5500);assert(page.url().endsWith('/play/movie-1'));
 env.state.preferences.subtitle_language='zh';env.state.profileDelay=500;await page.reload();await visible(page,'中文字幕示例');assert(env.state.subtitleFetches>0);checks.push('player honors subtitles Off, preferred Chinese subtitles and disabled automatic next episode');await env.ctx.close();
 env=await setup();page=env.page;await page.goto(base+'/my');await openPersonal(page,'外观与语言');await page.getByRole('switch',{name:'大字模式',exact:true}).check();await page.waitForFunction(()=>document.documentElement.dataset.largeText==='true');await page.reload();await page.waitForFunction(()=>document.documentElement.dataset.largeText==='true');
 for (const [url, marker] of [[base, '继续观看'], [base+'/media/movie-1', '影片详情'], [base+'/my', '我的内容']]) { await page.goto(url); await visible(page, marker); assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth), `large-text overflow at 1440px on ${url}`); }
 await page.screenshot({path:path.join(outputDir,'large-text-1440.png'),fullPage:true});
 await page.goto(base+'/my');await openPersonal(page,'外观与语言');await page.getByText('浅色',{exact:true}).click();await page.waitForFunction(()=>document.documentElement.dataset.theme==='light');
 for (const [url, marker] of [[base, '继续观看'], [base+'/media/movie-1', '影片详情'], [base+'/my', '我的内容']]) { await page.goto(url); await visible(page, marker); assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth), `large-text light-theme overflow at 1440px on ${url}`); }
 await page.screenshot({path:path.join(outputDir,'large-text-1440-light.png'),fullPage:true});assert.deepEqual(env.errors,[]);checks.push('large text at 1440px has no horizontal overflow on home, detail and my pages in dark and light themes');await env.ctx.close();
 env=await setup({admin:true});page=env.page;await page.goto(base+'/my');await page.getByRole('button',{name:'家人与用户'}).click();await page.getByRole('button',{name:'创建家庭邀请',exact:true}).waitFor();assert.deepEqual(env.errors,[]);checks.push('my page links parent family management directly to the admin family tab');await env.ctx.close();
 env=await setup({admin:true});page=env.page;await page.goto(base+'/my');await page.locator('.nv-rail-footer-actions').getByRole('button',{name:'设置',exact:true}).click();
 await page.getByRole('tab',{name:/影片库/}).waitFor();assert.equal(await page.getByRole('dialog').getByRole('searchbox').count(),0);
 await page.getByRole('tab',{name:'家人与用户',exact:true}).click();await page.getByRole('button',{name:'创建家庭邀请',exact:true}).waitFor();await page.getByRole('button',{name:'创建家庭邀请',exact:true}).click();
 await page.getByRole('textbox',{name:'家庭邀请链接',exact:true}).waitFor();const invitationURL=await page.getByRole('textbox',{name:'家庭邀请链接',exact:true}).inputValue();assert(invitationURL.endsWith('/login#invite=family-once'));assert.equal(env.state.invites.length,1);
 await page.getByRole('button',{name:'撤销邀请',exact:true}).click();await page.getByRole('textbox',{name:'家庭邀请链接',exact:true}).waitFor({state:'hidden'});assert.equal(env.state.invites.length,0);
 await page.goto(invitationURL);await visible(page,'家人邀请你加入！设置账号密码后即可一起看片。');assert.equal(await page.getByRole('textbox',{name:'邀请码',exact:true}).inputValue(),'family-once');assert.deepEqual(env.errors,[]);checks.push('family invite creates a one-use link, revokes it, and pre-fills registration with public signups closed');await env.ctx.close();
 env=await setup({admin:true,empty:true});page=env.page;
 await page.goto(base+'/admin');
 const addFolder=page.getByRole('button',{name:'添加影片文件夹',exact:true});await addFolder.waitFor();
 assert.equal(await addFolder.count(),1);await addFolder.click();
 const libraryModal=page.getByRole('dialog',{name:'添加影片文件夹',exact:true});await libraryModal.waitFor();assert.equal(await libraryModal.getByPlaceholder('请输入媒体库名称').inputValue(),'电影');
 await libraryModal.getByRole('button',{name:/^电视节目/}).click();assert.equal(await libraryModal.getByPlaceholder('请输入媒体库名称').inputValue(),'电视节目');
 await libraryModal.getByPlaceholder('请输入媒体库名称').fill('家里的故事');await libraryModal.getByRole('button',{name:/^混合影片/}).click();assert.equal(await libraryModal.getByPlaceholder('请输入媒体库名称').inputValue(),'家里的故事');
 await libraryModal.getByPlaceholder(/主路径/).fill('/media/family');env.state.failScan=true;
 await libraryModal.getByRole('button',{name:'添加并查找影片',exact:true}).evaluate(button=>{button.click();button.click()});
 await libraryModal.waitFor({state:'hidden'});assert.equal(env.state.libraryCreates,1);assert.equal(env.state.scans,1);assert.equal(env.state.libraryBody.organize_output_dir,'');assert.equal(env.state.libraryBody.auto_organize_mode,'rule_only');
 await visible(page,'更新失败');await page.getByRole('button',{name:'检查路径',exact:true}).waitFor();
 env.state.failScan=false;env.state.scanPhases=[{library_id:'created-library',library_name:'家里的故事',phase:'scanning',current:1,total:2}];
 await page.getByRole('button',{name:'更新影片',exact:true}).click();await page.getByRole('progressbar',{name:'正在查找影片'}).waitFor();
 env.state.scanFailures={'created-library':'文件夹无法访问。请确认已挂载，并允许服务读取。'};
 env.state.scanPhases=[];await visible(page,env.state.scanFailures['created-library']);
 await page.reload();await visible(page,env.state.scanFailures['created-library']);
 await page.getByRole('button',{name:'检查路径',exact:true}).click();await page.getByRole('dialog').waitFor();
 await page.waitForFunction(()=>document.querySelector('input[placeholder^="主路径"]')?.value==='/media/family');
 assert.equal(await page.getByRole('dialog').getByPlaceholder(/主路径/).inputValue(),'/media/family');
 assert.deepEqual(env.errors,[]);checks.push('default management opens library setup, avoids duplicate creation, and surfaces saved scan failures with a direct path editor');await env.ctx.close();
 env=await setup({admin:true,mobile:true});page=env.page;await page.goto(base+'/my');
 await page.getByRole('button',{name:'家人与用户'}).click();
 await page.getByRole('tab',{name:'系统诊断'}).click();
 assert.equal(await page.getByRole('button',{name:'清空数据',exact:true}).count(),0);
 await visible(page,'危险操作');await page.getByText('危险操作',{exact:true}).click();
 await page.getByRole('button',{name:'清空数据',exact:true}).waitFor();
 await page.goto(base+'/admin#dashboard');await page.getByRole('tab',{name:'系统诊断',selected:true}).waitFor();
 assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 assert.deepEqual(env.errors,[]);checks.push('mobile admin can reach advanced settings; cleanup is collapsed and the old dashboard link still works');await env.ctx.close();
 env=await setup();page=env.page;env.state.favoriteTitle='上个账号的影片';env.state.delayFavorites=true;
 await page.goto(base+'/favorites');for(let tries=0;!env.state.favoriteRequests&&tries<500;tries++) await new Promise(resolve=>setTimeout(resolve,10));assert(env.state.favoriteRequests,'favorites request did not start');env.state.favoriteTitle='当前账号的影片';
 await page.evaluate(async(authURL)=>{const {useAuthStore}=await import(authURL);useAuthStore.getState().setAuth('second-token',{id:'second-viewer',username:'第二位家人',role:'user'})},authURL);
 await visible(page,'当前账号的影片');await page.waitForTimeout(800);assert.equal(await page.getByText('上个账号的影片',{exact:true}).count(),0);
 env.state.favoriteTitle='重新登录后的影片';await page.evaluate(async(authURL)=>{const {useAuthStore}=await import(authURL);useAuthStore.getState().setAuth('fixture-token',{id:'viewer',username:'家人',role:'user'})},authURL);
 await visible(page,'重新登录后的影片');assert.equal(await page.getByText('当前账号的影片',{exact:true}).count(),0);assert.deepEqual(env.errors,[]);checks.push('switching accounts isolates cached favorites and rejects delayed responses from the previous account');await env.ctx.close();
 }
 if(!process.env.FAMILY_DEVICES_ONLY&&!process.env.FAMILY_HOME_RETURN_ONLY){
 env=await setup({child:true,mobile:true});page=env.page;let childSockets=0;page.on('websocket',socket=>{if(new URL(socket.url()).pathname==='/api/ws')childSockets++});
 await page.goto(base+'/my');await visible(page.locator('.nv-my-page'),'儿童空间');await openPersonal(page,'播放器');assert.equal(await page.getByRole('switch',{name:'自动播放下一集',exact:true}).isDisabled(),true);await visible(page,'今天的观看时间');assert.equal(await page.getByRole('link',{name:/观影统计/}).count(),0);assert.equal(await page.getByRole('link',{name:/播放列表/}).count(),0);assert.equal(await page.getByRole('button',{name:'创建家庭邀请',exact:true}).count(),0);
 await page.goto(base+'/admin');await visible(page,'继续观看');assert.equal(new URL(page.url()).pathname,'/');assert.equal(childSockets,0);assert.deepEqual(env.errors,[]);checks.push('child account shows its own space, hides adult management and unsupported menus, and does not connect to global events');
 await page.clock.install();await page.goto(base+'/play/movie-1');await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);env.state.revokeMedia=true;await page.clock.fastForward(15_000);await visible(page,'这部影片暂未向儿童账号开放');assert.equal(await page.locator('video').count(),0);assert.deepEqual(env.errors,[]);checks.push('web player revalidates child visibility and stops after a parent withdraws approval');await env.ctx.close();
 env=await setup({child:true});page=env.page;env.state.familyLimit=3600;env.state.familyRemaining=1800;
 await page.goto(base);await page.getByTestId('family-remaining-chip').waitFor({state:'visible',timeout:10000});
 assert.match(await page.getByTestId('family-remaining-chip').textContent(),/今天还可看 30 分钟/);
 checks.push('child home shows a persistent remaining-time chip');
 await page.goto(base+'/play/movie-1');await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);
 await page.getByTestId('family-remaining-pill').waitFor({state:'visible',timeout:10000});
 assert.match(await page.getByTestId('family-remaining-pill').textContent(),/还剩 \d+ 分钟/);
 assert.equal(await page.getByTestId('player-status-pill').textContent(),'直接播放');
 checks.push('child player shows a persistent remaining-time pill and the public playback status');
 await env.ctx.close();
 env=await setup({admin:true});page=env.page;
 await page.route('**/family-children-test',route=>route.fulfill({contentType:'text/html',body:`<!doctype html><html><head><meta charset="UTF-8"></head><body><div id="root"></div><script type="module">
 import RefreshRuntime from '/@react-refresh';RefreshRuntime.injectIntoGlobalHook(window);window.$RefreshReg$=()=>{};window.$RefreshSig$=()=>type=>type;window.__vite_plugin_react_preamble_installed__=true;
 </script><script type="module">
 import React from '${reactURL}';const {useState}=React;import ReactDOM from '${reactDOMURL}';const {createRoot}=ReactDOM;
 import UsersTab from '/src/components/admin/UsersTabContent.tsx';import {ToastProvider} from '${toastURL}';import {DialogProvider} from '${dialogURL}';
 import '/src/styles/global.css';import '/src/styles/fluent.css';import '/src/styles/design-system.css';import '/src/styles/admin-design-system.css';import '/src/styles/ui.css';
 function Harness(){const [users,setUsers]=useState([{id:'child-test',username:'小朋友',role:'user',created_at:'2026-10-26T00:00:00Z'}]);return React.createElement(UsersTab,{users,setUsers})}
 createRoot(document.getElementById('root')).render(React.createElement(ToastProvider,null,React.createElement(DialogProvider,null,React.createElement(Harness))));
 </script></body></html>`}));
 await page.goto(base+'/family-children-test');await page.getByRole('button',{name:'管理 小朋友',exact:true}).click();await page.getByRole('button',{name:'权限',exact:true}).click();await page.getByRole('switch',{name:'儿童空间',exact:true}).check();
 assert.equal(await page.locator('select').inputValue(),'G');assert.equal(await page.locator('select option[value="NC-17"]').count(),0);
 await page.getByRole('button',{name:'家里的影片',exact:true}).click();await page.locator('select').selectOption('PG');await page.getByRole('switch',{name:'允许儿童自动连播',exact:true}).check();await page.screenshot({path:path.join(outputDir,'child-permissions.png'),fullPage:true});await page.getByRole('button',{name:'保存权限',exact:true}).click();await visible(page,'权限已保存，该账号需要重新登录');assert.equal(env.state.policy.child_mode,true);assert.equal(env.state.policy.allow_auto_play_next,true);assert.equal(env.state.policy.allowed_libraries,'lib-1');assert.equal(env.state.policy.max_rating_level,'PG');
 checks.push('parent enables child policy with explicit libraries and a child-appropriate rating; adult ratings are unavailable');
 await page.getByRole('button',{name:'新建用户',exact:true}).click();const newChild=page.getByRole('dialog',{name:'创建新用户',exact:true});await newChild.waitFor();await newChild.getByPlaceholder('至少 3 位',{exact:true}).fill('new-child');await newChild.getByPlaceholder('至少 6 位，首次登录须修改',{exact:true}).fill('child-password');await newChild.getByRole('switch',{name:'创建为儿童账号',exact:true}).check();await newChild.getByRole('button',{name:'创建',exact:true}).click();await newChild.waitFor({state:'hidden'});assert.equal(env.state.createdUser.child_mode,true);assert.equal(env.state.createdUser.role,'user');assert.deepEqual(env.errors,[]);checks.push('parent can create a child account that starts with no permitted library');await env.ctx.close();
 env=await setup({admin:true});page=env.page;env.state.mpaa='PG-13';
 await page.goto(base+'/media/movie-1');
 await page.getByRole('button',{name:'更多操作'}).click();await page.getByRole('tab',{name:'影片管理',exact:true}).click();await page.getByRole('menuitem',{name:/家长分级/}).click();await page.getByTestId('family-rating-card').waitFor({state:'visible',timeout:10000});
 assert.equal(await page.getByText('更多信息与片段',{exact:true}).count(),1);
 await visible(page,'参考分级：PG-13 · 本地 NFO。请核对影片是否匹配并确认适合观看。');assert.equal(env.state.rating,'');await page.waitForFunction(()=>document.querySelector('select[aria-label="家庭内容分级"]')?.value==='PG-13');assert.equal(await page.getByRole('combobox',{name:'家庭内容分级'}).inputValue(),'PG-13');await page.getByRole('button',{name:'确认建议分级',exact:true}).click();
 await visible(page,'家庭分级已更新');assert.equal(env.state.rating,'PG-13');
 await page.reload();await page.getByRole('button',{name:'更多操作'}).click();assert.equal(await page.getByTestId('family-rating-card').count(),0);await page.getByRole('tab',{name:'影片管理',exact:true}).click();await page.getByRole('menuitem',{name:'家长分级：PG-13',exact:true}).click();await page.getByTestId('family-rating-card').waitFor({state:'visible',timeout:10000});
 assert.deepEqual(env.errors,[]);checks.push('parent rating editor opens from hero menu, source suggestion remains unconfirmed until explicitly saved, and the persisted rating is displayed in the menu on reload');await env.ctx.close();
 env=await setup({admin:true});page=env.page;env.state.mpaa='PG-13';await page.goto(base+'/media/movie-1');await page.getByRole('button',{name:'更多操作'}).click();await page.getByRole('tab',{name:'影片管理',exact:true}).click();await page.getByRole('menuitem',{name:/家长分级/}).click();await page.getByRole('combobox',{name:'家庭内容分级',exact:true}).selectOption('G');env.state.failRating=true;await page.getByRole('button',{name:'保存分级',exact:true}).click();await visible(page,'分级未能保存，请重试');assert.equal(env.state.rating,'');env.state.failRating=false;await page.getByRole('button',{name:'保存分级',exact:true}).click();await visible(page,'家庭分级已更新');assert.equal(env.state.rating,'G');await page.getByRole('combobox',{name:'家庭内容分级',exact:true}).selectOption('');await page.getByRole('button',{name:'保存分级',exact:true}).click();await page.waitForTimeout(150);assert.equal(env.state.rating,'');assert.deepEqual(env.errors,[]);checks.push('parent reviews or withdraws movie ratings and failed saves do not claim success');await env.ctx.close();
 env=await setup({admin:true});page=env.page;env.state.includeLibraryInfo=true;await page.goto(base+'/media/movie-1');
 await page.getByRole('button',{name:'更多操作'}).click();await page.getByRole('tab',{name:'影片管理',exact:true}).click();await page.getByRole('menuitem',{name:'手动匹配影片',exact:true}).click();
 const matchDialog=page.getByRole('dialog');await matchDialog.waitFor();await matchDialog.getByRole('button',{name:'搜索',exact:true}).click();await matchDialog.getByText('匹配 101 分',{exact:true}).waitFor();
 assert.equal(await matchDialog.locator('img[src*="image.tmdb.org/t/p/w92"]').count(),2);
 assert.equal(await matchDialog.getByText('2024',{exact:true}).count(),1);
 assert.equal(await matchDialog.getByText('一部关于家庭的示例影片。',{exact:true}).count(),1);
 await page.keyboard.press('Escape');await matchDialog.waitFor({state:'hidden'});
 await page.getByRole('button',{name:'更多操作'}).click();await page.getByRole('tab',{name:'影片管理',exact:true}).click();await page.getByRole('menuitem',{name:'刷新元数据',exact:true}).click();
 const modeDialog=page.getByRole('dialog',{name:'重新刮削元数据'});await modeDialog.waitFor();
 assert.equal(await modeDialog.getByRole('radio',{name:/只补缺失/}).getAttribute('aria-checked'),'true');
 assert.equal(await modeDialog.getByRole('radio',{name:/全部替换/}).getAttribute('aria-checked'),'false');
 await modeDialog.getByRole('button',{name:'开始刮削',exact:true}).click();await visible(page,'元数据刷新成功');assert.equal(env.state.scrapeBody.mode,'fill-missing');
 await page.getByRole('button',{name:'更多操作'}).click();await page.getByRole('tab',{name:'影片管理',exact:true}).click();await page.getByRole('menuitem',{name:'编辑元数据',exact:true}).click();
 const editDialog=page.getByRole('dialog');await editDialog.waitFor();
 const lockSwitch=editDialog.getByRole('switch',{name:'锁定简介字段'});await lockSwitch.waitFor();
 assert.equal(await lockSwitch.getAttribute('aria-checked'),'false');
 await lockSwitch.click();assert.equal(await lockSwitch.getAttribute('aria-checked'),'true');
 assert.equal(await editDialog.getByRole('switch',{name:'锁定标题字段'}).getAttribute('aria-checked'),'false');
 await editDialog.getByRole('button',{name:'保存',exact:true}).click();await page.waitForTimeout(200);assert.equal(env.state.metadataUpdate.locked_fields,'["overview"]');
 assert.deepEqual(env.errors,[]);checks.push('manual match candidates show poster, year, overview and backend-computed match score; rescrape offers fill-missing by default and posts the chosen mode; edit form has per-field lock switches and persists locked_fields');await env.ctx.close();
 env=await setup({child:true});page=env.page;env.state.familyLimit=60;env.state.familyRemaining=2;
 await page.clock.install();await page.goto(base+'/play/movie-1');await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);await page.clock.fastForward(2100);await visible(page,'今天的观看时间已用完，休息一下吧');assert.equal(await page.locator('video').count(),0);assert.equal(env.state.viewingStarts,1);assert.deepEqual(env.errors,[]);checks.push('limited child stops at the final server grant deadline even with buffered video');await page.screenshot({path:path.join(outputDir,'daily-limit.png'),fullPage:true});await env.ctx.close();
 env=await setup({child:true});page=env.page;env.state.familyLimit=60;await page.goto(base+'/play/movie-1');await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);await page.locator('video').evaluate(v=>v.pause());await page.waitForFunction(()=>document.querySelector('video')?.paused);for(let tries=0;!env.state.viewingStops&&tries<100;tries++) await new Promise(resolve=>setTimeout(resolve,10));assert.equal(env.state.viewingStops,1);await page.locator('video').evaluate(v=>v.play());await page.waitForFunction(()=>!document.querySelector('video')?.paused);for(let tries=0;env.state.viewingStarts<2&&tries<100;tries++) await new Promise(resolve=>setTimeout(resolve,10));assert.equal(env.state.viewingStarts,2);await page.locator('video').evaluate(v=>v.pause());for(let tries=0;env.state.viewingStops<2&&tries<100;tries++) await new Promise(resolve=>setTimeout(resolve,10));assert.equal(env.state.viewingStops,2);await page.keyboard.press('ArrowRight');await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=40&&!document.querySelector('video')?.paused);assert.equal(env.state.viewingStarts,3);assert.deepEqual(env.errors,[]);checks.push('pause releases time; resume and paused seeking each obtain a new grant before playback');await env.ctx.close();
 env=await setup({child:true});page=env.page;env.state.familyLimit=60;env.state.denyStart=true;await page.goto(base+'/play/movie-1');await visible(page,'今天的观看时间已用完，休息一下吧');assert.equal(await page.locator('video').count(),0);checks.push('exhausted child budget prevents creating a player before any media loads');await env.ctx.close();
 env=await setup({child:true});page=env.page;env.state.familyLimit=60;env.state.failRenew=true;await page.clock.install();await page.goto(base+'/play/movie-1');await page.waitForFunction(()=>document.querySelector('video')?.currentTime>=30);await page.clock.fastForward(5100);await visible(page,'暂时无法确认观看时间，请稍后重试');assert.equal(await page.locator('video').count(),0);assert.equal(env.state.viewingRenews,1);checks.push('failed authorization renewal stops the limited child player without silently continuing');await env.ctx.close();
 }
 if(!process.env.FAMILY_CHILDREN_ONLY&&!process.env.FAMILY_HOME_RETURN_ONLY){
 const paired={};let requester=await setup({unauthenticated:true,pairingState:paired,mobile:true});page=requester.page;await page.goto(base+'/login');await page.getByRole('button',{name:'用已登录设备授权',exact:true}).click();await page.getByRole('textbox',{name:'设备名称',exact:true}).fill('客厅平板');await page.getByRole('button',{name:'生成配对码',exact:true}).click();await visible(page,fixturePairCode(1));
 assert((await page.getByRole('img',{name:'用已登录手机扫描的设备配对二维码',exact:true}).getAttribute('src')).startsWith('data:image/svg+xml'));assert.equal(paired.approved,false);assert(!page.url().includes(paired.request.secret));await page.screenshot({path:path.join(outputDir,'device-pairing.png'),fullPage:true});
 const approver=await setup({admin:true,pairingState:paired});const approval=approver.page;await approval.goto(base+'/pair#code='+encodeURIComponent(paired.request.code));await visible(approval,paired.request.code);await visible(approval,'客厅平板');assert.equal(paired.approved,false);await visible(approval,'这会让新设备拥有管理员权限。给家人使用时，请先登录对应家人的账号。');await approval.getByRole('button',{name:'确认授权此账号',exact:true}).click();await visible(approval,'已确认，请回到新设备。配对只可使用一次。');
 await requester.page.waitForURL(base+'/');assert.equal(paired.consumed,true);assert.equal(await requester.page.evaluate(()=>JSON.parse(localStorage.getItem('nowen-auth')).state.token),'paired-token');assert.equal(await requester.page.evaluate(()=>JSON.parse(localStorage.getItem('nowen-auth')).state.user.role),'admin');assert.deepEqual(requester.errors,[]);assert.deepEqual(approver.errors,[]);checks.push('new device renders a local QR code; a second logged-in device reviews identity and explicitly authorizes one-time login');await requester.ctx.close();await approver.ctx.close();
 env=await setup({unauthenticated:true});page=env.page;await page.clock.install();await page.goto(base+'/login');await page.getByRole('button',{name:'用已登录设备授权',exact:true}).click();await page.getByRole('button',{name:'生成配对码',exact:true}).click();await visible(page,fixturePairCode(1));await page.clock.fastForward(300100);await visible(page,'配对码已失效，请重新生成');await page.getByRole('button',{name:'重新生成配对码',exact:true}).click();await visible(page,fixturePairCode(2));assert.equal(env.state.pairing.created,2);await page.getByRole('button',{name:'返回账号登录',exact:true}).click();await page.getByRole('textbox',{name:'用户名',exact:true}).waitFor();for(let tries=0;!env.state.pairing.cancelled&&tries<100;tries++)await new Promise(resolve=>setTimeout(resolve,10));assert.equal(env.state.pairing.cancelled,true);assert.deepEqual(env.errors,[]);checks.push('expired pairing stops polling, regenerates a fresh request and cancels when returning to password login');await env.ctx.close();
 env=await setup();page=env.page;await page.goto(base+'/my');await openPersonal(page,'登录设备');await visible(page,'客厅设备');await page.getByRole('button',{name:'退出 客厅设备',exact:true}).click();await page.getByRole('button',{name:'取消',exact:true}).click();assert.equal(env.state.deletedDevice,undefined);env.state.failDeviceDelete=true;await page.getByRole('button',{name:'退出 客厅设备',exact:true}).click();await page.getByRole('button',{name:'确认退出',exact:true}).click();await visible(page,'设备未能退出，请重试');await visible(page,'客厅设备');env.state.failDeviceDelete=false;await page.getByRole('button',{name:'退出 客厅设备',exact:true}).click();await page.getByRole('button',{name:'确认退出',exact:true}).click();await visible(page,'设备已退出');assert.equal(env.state.deletedDevice,'device-living');assert.equal(env.state.devices.length,1);assert.equal(await page.evaluate(()=>JSON.parse(localStorage.getItem('nowen-auth')).state.isAuthenticated),true);await page.screenshot({path:path.join(outputDir,'login-devices.png'),fullPage:true});await page.getByRole('button',{name:/^退出全部设备/}).click();await page.getByRole('button',{name:'确认退出',exact:true}).click();await page.waitForURL(base+'/login');assert.equal(env.state.revokeAllCount,1);assert.equal(await page.evaluate(()=>JSON.parse(localStorage.getItem('nowen-auth')).state.isAuthenticated),false);assert.deepEqual(env.errors,[]);checks.push('device removal confirms intent, preserves state on failure, leaves other sessions active and signs out after all-device revocation');await env.ctx.close();
 env=await setup();page=env.page;await page.goto(base+'/my');await openPersonal(page,'登录设备');env.state.forceDeviceRevoke=true;await page.evaluate(()=>window.dispatchEvent(new Event('focus')));await page.waitForURL(base+'/login');await page.getByRole('button',{name:'用已登录设备授权',exact:true}).waitFor();assert.equal(await page.evaluate(()=>JSON.parse(localStorage.getItem('nowen-auth')).state.isAuthenticated),false);assert.deepEqual(env.errors,[]);checks.push('an already-open page detects device revocation on focus and cannot restore access through refresh');await env.ctx.close();
 env=await setup({unauthenticated:true});page=env.page;await page.goto(base+'/pair#code='+encodeURIComponent(fixturePairCode(1)));await page.getByRole('link',{name:'登录后确认',exact:true}).click();await page.getByRole('textbox',{name:'用户名',exact:true}).fill('family');await page.getByLabel('密码',{exact:true}).fill('family-password');await page.getByRole('button',{name:'开场放映',exact:true}).click();await visible(page,fixturePairCode(1));await page.getByRole('button',{name:'确认授权此账号',exact:true}).waitFor();assert.equal(env.state.pairing.approved,undefined);assert.deepEqual(env.errors,[]);checks.push('QR approval survives password login and still requires a separate explicit review and confirmation');await env.ctx.close();
 }
 const report = {passed:checks.length,checks,outputDir};
 fs.writeFileSync(path.join(outputDir, 'report.json'), JSON.stringify(report,null,2));
 console.log(JSON.stringify(report,null,2));
})().catch(e=>{console.error(e);process.exitCode=1}).finally(async()=>{await browser?.close()});
