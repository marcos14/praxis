// Service worker of the Praxis panel: only the notifications on the device (docs/COORDENADOR.md 8.9).
// It keeps no page and no answer of the API in a cache: what the panel shows always comes from the
// controller, and a device offline sees that it is offline.
'use strict';

const icon='/img/icon-192.png';

// A push is a notification the controller already wrote (notify.Pusher): title, body, tag, the
// address to open and, for a safe action only, the button that applies it. A browser shows a
// notification for every push, so a message it cannot read still says where to look.
self.addEventListener('push',event=>{
  let n={title:'Praxis',body:'Uma decisão aguarda você no Praxis',url:'/#/sua-vez',actions:[]};
  try{if(event.data)n={...n,...event.data.json()};}catch{}
  const opts={body:n.body,icon,badge:icon,lang:'pt-BR',data:{url:n.url,question:n.question||'',act:n.act||'',done:n.done||''},actions:(n.actions||[]).slice(0,2)};
  // The same tag replaces the notification of the same question: an update or the answer of another
  // person comes in silence, a new question makes a sound.
  if(n.tag){opts.tag=n.tag;opts.renotify=!n.silent;}
  opts.silent=!!n.silent;
  event.waitUntil(self.registration.showNotification(n.title,opts));
});

// The button "Aplicar recomendação" answers the question as the person (the cookie of the session),
// by the route of the question with via=notification: the controller takes only a safe action from
// there. The answer becomes a short notification; without a session, the panel opens on the demand.
self.addEventListener('notificationclick',event=>{
  const n=event.notification,d=n.data||{};
  n.close();
  if(event.action==='apply'&&d.question&&d.act){event.waitUntil(apply(d));return;}
  event.waitUntil(open(d.url||'/#/sua-vez'));
});

async function apply(d){
  let text='Abra o Praxis para responder';
  try{
    const res=await fetch('/api/v1/questions/'+encodeURIComponent(d.question)+'/answer',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify({action:d.act,via:'notification'})});
    if(res.ok)text=d.done||'Feito';
    else if(res.status===401){await open(d.url);return;}
    else{const body=await res.json().catch(()=>({}));if(res.status===409&&/^Já respondida/.test(body.error||''))text=body.error.replace(/\.$/,'');}
  }catch{}
  // The same tag as the question: the result takes its place.
  const tag=d.question?d.question:'praxis-result';
  await self.registration.showNotification('Praxis',{body:text,icon,badge:icon,lang:'pt-BR',tag,silent:true,data:{url:d.url}});
}

// Opens the address in a window of the panel already open (the panel follows the hash), or in a new one.
async function open(url){
  const list=await self.clients.matchAll({type:'window',includeUncontrolled:true});
  for(const c of list){
    if(new URL(c.url).origin!==self.location.origin)continue;
    try{c.postMessage({type:'praxis-open',url});await c.focus();return;}catch{}
  }
  await self.clients.openWindow(url);
}

// The browser renewed the subscription: the controller learns the new address of the device in place
// of the old one (with the cookie of the session; without one, the device goes on with the old
// address until the person opens "Meus aparelhos").
self.addEventListener('pushsubscriptionchange',event=>{
  event.waitUntil((async()=>{
    const old=event.oldSubscription;
    let sub=event.newSubscription;
    if(!sub&&old&&old.options)sub=await self.registration.pushManager.subscribe(old.options);
    if(!sub)return;
    const body={...sub.toJSON(),old_endpoint:old?old.endpoint:''};
    delete body.expirationTime;
    await fetch('/api/v1/me/devices',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)}).catch(()=>{});
  })());
});

// A new version of the worker takes over at once: it holds no cache to migrate.
self.addEventListener('install',()=>self.skipWaiting());
self.addEventListener('activate',event=>event.waitUntil(self.clients.claim()));
