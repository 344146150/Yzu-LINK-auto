// Only the pinned HTTPS page opened with the explicit one-shot marker.
function trySubmit(){
 if(location.href!==approvedPage+'#campuslink-once'||window.top!==window||location.protocol!=='https:')return
 history.replaceState(history.state,'',approvedPage)
 const key='campuslink-last-submit'
 let remaining=20
 const timer=setInterval(()=>{
  if(--remaining<=0||location.href!==approvedPage){clearInterval(timer);return}
  const forms=[...document.forms].filter(f=>f.querySelector('input[type=password]'))
  if(forms.length!==1)return
  const f=forms[0],visible=x=>x.getClientRects().length&&!x.disabled
  if(f.method!=='post'||new URL(f.action).origin!==location.origin||f.target&&f.target!=='_self')return
  const fields=[...f.querySelectorAll('input,textarea,select')].filter(x=>visible(x)&&!['hidden','submit','button'].includes(x.type))
  if(fields.length!==2||!fields.every(x=>x.matches('input:-webkit-autofill'))||!fields.some(x=>x.type==='password')||!fields.some(x=>['text','email','tel'].includes(x.type)))return
  const buttons=[...f.querySelectorAll('button,input')].filter(x=>x.type==='submit'&&visible(x))
  if(buttons.length!==1||['formaction','formmethod','formtarget','formnovalidate'].some(k=>buttons[0].hasAttribute(k))||!f.checkValidity())return
  clearInterval(timer)
  if(Date.now()-Number(sessionStorage.getItem(key)||0)<900000)return
  sessionStorage.setItem(key,String(Date.now()))
  f.requestSubmit(buttons[0])
 },400)
}
trySubmit()
