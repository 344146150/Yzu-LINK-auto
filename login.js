(async (id,pw)=>{
 if(window!==top||location.origin!=='https://sso.yzu.edu.cn'||location.pathname!=='/login'||location.hash)return
 const entry=new URL(location.href),values=entry.searchParams.getAll('service')
 if(values.length!==1)return
 let service
 try{service=new URL(values[0])}catch{return}
 const callback=service.origin===location.origin&&service.pathname==='/oauth2.0/callbackAuthorize'
 const campus=['http://10.245.2.20','https://10.245.2.20'].includes(service.origin)&&/^\/eportal\/index\.jsp(?:;jsessionid=[^/]*)?$/.test(service.pathname)
 if(service.username||service.password||service.hash||(!callback&&!campus)||window.__campusLogin)return
 // Compare decoded parameters. The SSO app rewrites URL escaping while it renders.
 const route=(raw,isForm=false)=>{
  let url
  try{url=new URL(raw,location.href)}catch{return 'o'}
  if(url.origin!==entry.origin||url.username||url.password)return 'o'
  if(url.pathname!=='/login'||url.hash&&url.hash!=='#/login')return 'a'
  const params=url.searchParams,targets=params.getAll('service')
  // The school's POST form may omit service. The live page must retain it.
  if((!isForm||targets.length)&&(targets.length!==1||targets[0]!==values[0]))return 'j'
  const keys=new Set([...params.keys(),...entry.searchParams.keys()])
  for(const key of keys){
   if(key==='service')continue
   const actual=params.getAll(key)
   if(isForm&&!actual.length)continue
   if((key==='locale'||key==='lang')&&actual.length<=1&&(!actual.length||/^[a-z]{2}(?:[-_][a-z]{2})?$/i.test(actual[0])))continue
   if(JSON.stringify(actual)!==JSON.stringify(entry.searchParams.getAll(key)))return 'j'
  }
  return ''
 }
 window.__campusLogin=true
 const wait=ms=>new Promise(ok=>setTimeout(ok,ms))
 const shown=n=>n.isConnected&&n.getClientRects().length&&getComputedStyle(n).visibility==='visible'
 const all=(s,p=document)=>[...p.querySelectorAll(s)].filter(shown)
 const one=a=>a.length===1?a[0]:null
 const text=n=>(n.innerText||n.value||'').replace(/\s+/g,'')
 const challenge=()=>all('input[autocomplete=one-time-code],input[placeholder*="验证码"],input[placeholder*="动态码"],input[name*="captcha" i],input[id*="captcha" i],iframe[src*="captcha" i],[class*="slider-verify" i]').length||/请拖动|请完成验证|请扫码确认|密码错误|认证失败|登录失败/.test(document.body.innerText)
 // WebView2 can signal navigation completion before the Angular form exists.
 const deadline=performance.now()+45000
 let reason='t',candidate,stableAt=0,lastInput=0
 const onInput=e=>{if(e.target?.matches?.('input'))lastInput=performance.now()}
 document.addEventListener('input',onInput,true)
 const setValue=(input,value)=>{
  const setter=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value')?.set
  if(!setter)return false
  setter.call(input,value)
  for(const type of ['input','change'])input.dispatchEvent(new Event(type,{bubbles:true}))
  return input.value===value
 }
 try{
  while(performance.now()<deadline){
   await wait(180)
   const now=performance.now()
   const changed=route(location.href)
   if(changed)return changed
   if(!document.body)continue
   if(challenge())return 'K'
   const pass=one(all('input[type=password]').filter(n=>!n.disabled))
   if(!pass||pass.readOnly||!(text(document.body)+document.title).includes('统一身份认证')){
    reason='t';candidate=null;continue
   }
   const form=pass.form,root=form||document
   const user=one(all('input',root).filter(n=>['text','tel','email','number'].includes(n.type)&&!n.readOnly&&!n.disabled))
   if(!user){reason='u';candidate=null;continue}
   const btn=one(all('button,a,input[type=submit],input[type=button],[role=button],div,span',root).filter(n=>text(n)==='登录'&&!all('*',n).some(c=>text(c)==='登录')))
   if(!btn){reason='l';candidate=null;continue}
   const button=btn.closest('button,a,input,[role=button]')||btn
   const actionIssue=()=>form&&route(form.action,true)
   if(actionIssue()==='j')return 'j'
   const safe=()=>!route(location.href)&&!actionIssue()&&!challenge()&&shown(pass)&&shown(user)&&shown(button)&&
    user.form===form&&pass.form===form&&(!button.form||button.form===form)&&
    !button.matches('[formaction],[formmethod],[formtarget],a[href^="http"]')&&
    (!form||(!form.target||form.target==='_self')&&(form.method==='post'||button.type!=='submit'))
   if(!safe()){reason='Q';candidate=null;continue}
   if(!candidate||candidate.user!==user||candidate.pass!==pass||candidate.button!==button||candidate.form!==form){
    candidate={user,pass,button,form}
    stableAt=now
    reason='r'
    continue
   }
   if(now-stableAt<500)continue
   if(user.value!==id||pass.value!==pw){
    if(now-lastInput<350){reason='r';continue}
    if(!safe()||candidate.user!==user||candidate.pass!==pass||candidate.button!==button||candidate.form!==form){reason='Q';continue}
    reason='r'
    if(user.value!==id&&!setValue(user,id))continue
    if(!safe()||user.value!==id){reason='Q';continue}
    if(pass.value!==pw&&!setValue(pass,pw))continue
    lastInput=performance.now()
    continue
   }
   if(now-lastInput<500)continue
   if(button.disabled||button.getAttribute('aria-disabled')==='true'){reason='d';continue}
   if(!safe()||user.value!==id||pass.value!==pw){reason='r';continue}
   button.click()
   return 'Y'
  }
  return reason
 }finally{document.removeEventListener('input',onInput,true)}
})
