chrome.runtime.onMessage.addListener((msg,sender,reply)=>{
 if(sender.id!==chrome.runtime.id||sender.frameId!==0||!sender.tab||msg!=='mobile')return
 const u=new URL(sender.url)
 if(u.origin!=='http://10.245.2.20'||!/^\/eportal\/index\.jsp(?:;|$)/.test(u.pathname))return
 fetch('http://127.0.0.1:39172/mobile-once',{method:'POST',headers:{'X-Local':'1'},credentials:'omit',redirect:'error',signal:AbortSignal.timeout(2500)})
 .then(r=>r.ok?r.text():'').then(s=>reply(s==='allow')).catch(()=>reply(false))
 return true
})
