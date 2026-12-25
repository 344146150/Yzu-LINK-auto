(async ()=>{
 const entry=new URL(location.href)
 if(window!==top||!['http://10.245.2.20','https://10.245.2.20'].includes(entry.origin)||entry.username||entry.password||
  !/^\/eportal\/index\.jsp(?:;jsessionid=[^/]*)?$/.test(entry.pathname)||window.__campusChoosing)return
 const label='移动互联网服务'
 const once=''
 const useSession=false
 const names=['学校互联网服务','联通互联网服务','移动互联网服务','电信互联网服务','校内免费服务']
 const wait=ms=>new Promise(ok=>setTimeout(ok,ms))
 let doc=document
 const all=(s,p=doc)=>Array.from(p.querySelectorAll(s))
 const only=a=>a.length===1?a[0]:null
 const clean=s=>String(s??'').replace(/[\s\u200b-\u200d\ufeff]/g,'')
 const text=n=>clean(n?.matches('input')?n.value:n?.innerText??n?.textContent)
 const shown=n=>n.isConnected&&Array.from(n.getClientRects()).some(r=>r.width>0&&r.height>0)&&
  getComputedStyle(n).visibility==='visible'&&getComputedStyle(n).opacity!=='0'
 const enabled=n=>shown(n)&&!n.matches(':disabled')&&!n.closest('[aria-disabled=true],[inert]')
 const activePage=()=>{
  const u=new URL(location.href)
  return u.origin===entry.origin&&!u.username&&!u.password&&u.pathname===entry.pathname&&u.hash===entry.hash&&
   u.searchParams.toString()===entry.searchParams.toString()
 }
 const challenge=()=>all('input[type=password],input[autocomplete=one-time-code],input[placeholder*="验证码"],iframe[src*="captcha" i]').some(shown)
 const controls='button,input[type=button],input[type=submit],input[type=image],a,[role=button],[onclick]'
 function connect(el){
  const css=side=>getComputedStyle(el,'::'+side).content.match(/^"(.*)"$/)?.[1]||''
  const icon=el.querySelector('img')
  const words=[text(el),el.getAttribute('aria-label'),el.title,el.alt,icon?.alt,css('before')+css('after')].map(clean)
  if(words.some(s=>/断开|注销|下线|退出|取消|disconnect|logout/i.test(s)))return false
  if(words.some(s=>/^[^\p{L}\p{N}]*连接(?:Login)?[^\p{L}\p{N}]*$/iu.test(s)))return true
  // Image-only links need a login identifier. Color and screen position alone are ambiguous.
  if(words.some(s=>s&&!/^(登录|Login|登录Login)$/i.test(s)))return false
  const style=getComputedStyle(el)
  if(!el.matches(controls)&&style.cursor!=='pointer')return false
  const hint=[el.id,el.className,el.getAttribute('src'),icon?.getAttribute('src'),style.backgroundImage].join(' ')
  return /(?:^|[\s_/-])(?:login|connect)(?:[-_]?(?:link|btn|button))?(?:[-_]div)?(?=\s|[.?#]|$)/i.test(hint)
 }
 function buttons(){
  const list=all(controls+',div,span,p,li,img,[aria-label],[title]').map(el=>el.closest(controls)||el)
  const targets=[...new Set(list)].filter(el=>shown(el)&&!el.closest('select,[role=option]')&&connect(el))
  return targets.filter(el=>!targets.some(n=>n!==el&&el.contains(n)))
 }
 const items=()=>all('li,[role=option],div,span,a,p,td,label,dd,dt,input[type=text],input[readonly],[role=combobox],.select2-selection__rendered,.combo-text')
  .filter(n=>enabled(n)&&names.includes(text(n))&&!all('*',n).some(c=>shown(c)&&names.includes(text(c))))
 function picker(){
  const native=all('select').filter(n=>enabled(n)&&[...n.options].some(o=>names.includes(text(o))))
  if(native.length)return only(native)
  const boxes=items().filter(n=>!n.closest('[role=option],[role=listbox]'))
  return only(boxes.filter(n=>!n.closest('li,ul,ol,dd')))||only(boxes)
 }
 const option=box=>only([...box.options].filter(o=>text(o)===label&&!o.matches(':disabled')))
 const selected=box=>box?.matches('select')?option(box)?.selected:text(box)===label
 let box
 function page(){
  if(!activePage())return 'g'
  if(!document.body)return 'p'
  const frames=all('iframe',document).filter(shown)
  let panel
  for(doc of [document,...frames.map(f=>f.contentDocument).filter(d=>d?.body)]){
   if(challenge())return 'k'
   const body=clean(doc.body.innerText)
   if(!/扬州大学校园网|校园网CampusNetwork|连接网络/i.test(body)&&
      !all('img[alt]').some(n=>shown(n)&&/扬州大学校园网/.test(clean(n.alt))))continue
   const field=picker()
   if(panel&&field&&box)return 's'
   if(!panel||field){panel=doc;box=field}
  }
  doc=panel
  if(!doc)return frames.length?'f':'p'
  if(!box)return 's'
  return box.matches('select')&&!option(box)?'Z':''
 }
 window.__campusChoosing=true
 const deadline=performance.now()+45000
 let issue
 while((issue=page())){
  if(issue==='g'||issue==='k'||performance.now()>=deadline)return issue
  await wait(250)
 }
 const panel=doc
 if(!await chrome.runtime.sendMessage('mobile')||!activePage())return
 issue=page()
 if(issue||panel!==doc)return issue||'f'
 if(!selected(box)){
  if(box.matches('select')){
   box.selectedIndex=option(box).index
   for(const type of ['input','change'])box.dispatchEvent(new Event(type,{bubbles:true}))
  }else{
   const opener=box
   opener.click()
   for(let n=0;n<40;n++){
    await wait(150)
    issue=page()
    if(issue&&issue!=='s'||doc!==panel)return issue||'f'
    const choices=items().filter(el=>!opener.contains(el)&&!el.contains(opener))
    const target=only(choices.filter(el=>text(el)===label))
    if(target){target.click();break}
    if(n===4&&!choices.length){
     const toggle=opener.closest('[role=combobox],.dropdown,.select,.select-box,.combo')||opener.parentElement
     const arrow=only(all('[aria-haspopup=listbox],.arrow,.caret,.combo-arrow,.select-arrow,.dropdown-toggle,.select2-selection__arrow',toggle).filter(enabled))
     if(arrow)arrow.click()
     else opener.dispatchEvent(new MouseEvent('mousedown',{bubbles:true,button:0}))
    }
   }
  }
 }
 // A service change can create the button or replace both controls.
 let last=null,session=useSession&&once&&doc===document
 const until=Math.max(deadline,performance.now()+10000)
 do{
  await wait(350)
  const stop=page()
  if(stop==='s'||stop==='Z'){issue=stop;last=null;continue}
  if(stop||doc!==panel)return stop||'f'
  // Only use the portal's current session. Never put stored credentials in this request.
  if(session&&selected(box)){
   if(last!==box){last=box;continue}
   last=null
   session=false
   try{
    if(sessionStorage.getItem('CampusLink-attempt')===once)return
    sessionStorage.setItem('CampusLink-attempt',once)
   }catch{return 'w'}
   try{
    const body=new URLSearchParams({service:label,queryString:entry.search.slice(1),userId:'',password:'',operatorUserId:'',operatorPwd:'',validcode:''})
    const r=await fetch('/eportal/InterFace.do?method=login',{method:'POST',body,mode:'same-origin',redirect:'error',signal:AbortSignal.timeout(4500)})
    if(r.status===429||r.status===403)return 'k'
    if(r.ok){
     const answer=await r.json()
     if(answer.result==='success')return 'y'
     if(/验证码|错误次数|锁定|频繁/.test(answer.message))return 'k'
    }
   }catch(err){
    if(err.name==='TimeoutError')return 'i'
   }
   if(!activePage())return 'g'
   sessionStorage.removeItem('CampusLink-attempt')
   continue
  }
  const list=buttons(),btn=only(list)
  issue=!selected(box)?'Z':!list.length?'c':!btn?'m':!enabled(btn)?'i':''
  if(issue){last=null;continue}
  if(last!==btn){last=btn;continue}
  if(once){
   try{
    if(sessionStorage.getItem('CampusLink-attempt')===once)return
    sessionStorage.setItem('CampusLink-attempt',once)
   }catch{return 'w'}
  }
  btn.click()
  return 'b'
 }while(performance.now()<until)
 return issue||'i'
})()
