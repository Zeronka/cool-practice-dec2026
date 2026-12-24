const assert = require('node:assert/strict');
const { test } = require('node:test');
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const base=new URL('/', process.env.BASE_URL || 'http://127.0.0.1:4174').href;
const token='mock', user={id:1,username:'alexander',privileges:0}, other={id:2,username:'lena',privileges:0};
const time='2025-01-01T13:00:00Z', editedAt='2025-01-01T13:05:00Z';
const chat=(id,title)=>({id,title,type:'group',created_at:time,owner_id:1,members:[user,other],last_message:null});
const [a,b]=[chat(9,'Команда А'),chat(10,'Команда Б')];
const original={id:1,chat_id:9,user_id:1,sent_at:time,edited_at:null,text:'Старое своё сообщение'};
const changed={...original,edited_at:editedAt,text:'Исправленное старое сообщение'};
const recent=Array.from({length:150},(_,i)=>({id:i+2,chat_id:9,user_id:2,sent_at:time,edited_at:null,text:'Новое '+(i+2)}));
function gate(){let release; const promise=new Promise(r=>release=r); return {promise,release};}
const launch=()=>chromium.launch({executablePath:process.env.CHROME_PATH});
async function fixture(browser, router, session=true, signedInUser=user){
  const context=await browser.newContext({ viewport:{width:1440,height:900} });
  if(session) await context.addInitScript(({user,token})=>{
    if(!localStorage.getItem('messenger_token')) { localStorage.setItem('messenger_token',token);localStorage.setItem('messenger_user',JSON.stringify(user)); }
  },{user:signedInUser,token});
  await context.route('**/*',async route=>{
    const url=new URL(route.request().url());
    if(url.origin!==new URL(base).origin)return route.abort();
    if(!url.pathname.startsWith('/api/v1/'))return route.continue();
    return router(route,url,route.request().method());
  });
  return context;
}
const heading=(page,name)=>page.locator('header').getByRole('heading',{name});
const wait=(p)=>p.waitFor({timeout:12000});
test('Issues #11 and #25: browser smoke against the documented API', { timeout: 90000 }, async()=>{
  const browser=await launch();
  try{
    {
      let storedOld=original;
      const patchSeen=gate(), ack=gate(), firstProbe=gate(), confirmPatch=gate(), deleteSeen=gate(), secondProbe=gate(), confirmDelete=gate();
      let mutation='';
      const ctx=await fixture(browser,async(route,u,method)=>{
        const query=u.searchParams;
        if(u.pathname.endsWith('/chats'))return route.fulfill({json:query.has('id')?(query.get('id')==='9'?a:b):[a,b]});
        if(u.pathname.endsWith('/messages')){
          if(method==='PATCH'){
            assert.deepEqual(route.request().postDataJSON(),{text:changed.text});patchSeen.release();await ack.promise;
            storedOld=changed; mutation='patch';return route.fulfill({json:changed});
          }
          if(method==='DELETE'){
            deleteSeen.release();storedOld=null;mutation='delete';return route.fulfill({json:{status:'deleted'}});
          }
          if(query.get('chat_id')==='10')return route.fulfill({json:[]});
          if(query.get('limit')==='1'){
            assert.equal(query.get('before'),'2');
            if(mutation==='patch') { firstProbe.release();await confirmPatch.promise; }
            if(mutation==='delete') { secondProbe.release();await confirmDelete.promise; }
            return route.fulfill({json:storedOld?[storedOld]:[]});
          }
          return route.fulfill({json:query.has('before')?(storedOld?[storedOld]:[]):recent});
        }
        return route.fulfill({status:404,json:{error:'mock route not defined'}});
      });
      const p=await ctx.newPage(); p.on('dialog',d=>d.accept());
      try{
        await p.goto(base+'#/chats/9');await wait(heading(p,'Команда А'));
        await p.getByRole('button',{name:/Загрузить предыдущие/}).click();
        const row=p.locator('.message-row').filter({hasText:original.text});await wait(row);
        await row.hover();await row.getByRole('button',{name:'Изменить'}).click();
        await p.getByRole('textbox',{name:'Текст сообщения'}).fill(changed.text);
        await p.getByRole('button',{name:'Сохранить'}).click();await patchSeen.promise;
        await p.locator('.chat-item').filter({hasText:'Команда Б'}).click();await wait(heading(p,'Команда Б'));
        assert.equal(await p.locator('.message-row').count(),0);
        await p.locator('.chat-item').filter({hasText:'Команда А'}).click();await wait(heading(p,'Команда А'));
        await p.getByRole('button',{name:/Загрузить предыдущие/}).click();await wait(row);
        ack.release();await firstProbe.promise;
        assert.equal(await row.count(),1);assert.equal(await p.getByText(changed.text,{exact:true}).count(),0);
        confirmPatch.release();
        const edited=p.locator('.message-row').filter({hasText:changed.text});await wait(edited);await wait(edited.getByText('изменено'));
        await edited.hover();await edited.getByRole('button',{name:'Удалить'}).click();await deleteSeen.promise;await secondProbe.promise;
        assert.equal(await edited.count(),1);confirmDelete.release();await edited.waitFor({state:'detached',timeout:9000});
        console.log('PASS: старый PATCH переживает A→B→A; PATCH и DELETE подтверждаются только GET before=2');
      }finally{ ack.release();confirmPatch.release();confirmDelete.release();await ctx.close(); }
    }
    {
      const ctx=await fixture(browser,async(route,u)=>{
        if(u.pathname.endsWith('/auth/login'))return route.fulfill({json:{token,user,expires_in:21600}});
        if(u.pathname.endsWith('/chats'))return route.fulfill({json:[]});
        if(u.pathname.endsWith('/users'))return route.fulfill({json:[user,other]});
        return route.fulfill({status:404,json:{error:'mock route not defined'}});
      },false);
      const p=await ctx.newPage();await p.goto(base+'#/people');
      await p.getByLabel('Имя пользователя').fill(user.username);await p.getByLabel('Пароль',{exact:true}).fill('password23');await p.getByRole('button',{name:/Войти/}).click();
      await wait(p.getByRole('dialog',{name:'Найти людей'}).getByText('lena',{exact:true}));
      assert.equal(new URL(p.url()).hash,'#/people');
      await p.getByRole('button',{name:'Закрыть список людей'}).click();
      await p.waitForURL('**/#/chats'); console.log('PASS: вход по прямой ссылке на Людей и закрытие без ухода из приложения');await ctx.close();
    }
    {
      const ack=gate(), invalidPoll=gate();let rotating=false;
      const ctx=await fixture(browser,async(route,u,method)=>{
        if(u.pathname.endsWith('/users')&&method==='PATCH'){
          rotating=true;await ack.promise;
          return route.fulfill({json:{...user,token:'renewed',password_version:2}});
        }
        if(u.pathname.endsWith('/chats')){
          if(rotating&&route.request().headers().authorization==='Bearer mock'){
            await route.fulfill({status:401,json:{error:'unauthorized'}}); invalidPoll.release();return;
          }
          return route.fulfill({json:[]});
        }
        return route.fulfill({status:404,json:{error:'mock route not defined'}});
      });
      const p=await ctx.newPage();
      try{
        await p.goto(base+'#/chats');await p.getByRole('button',{name:'Настройки профиля'}).click();
        await p.getByLabel('Новый пароль').fill('changedPassword');await p.getByRole('button',{name:'Сохранить изменения'}).click();
        await invalidPoll.promise;assert.equal(new URL(p.url()).hash,'#/chats');ack.release();
        await p.waitForFunction(()=>localStorage.getItem('messenger_token')==='renewed');
        assert.equal(new URL(p.url()).hash,'#/chats');await wait(p.getByRole('status').getByText('Профиль обновлён'));
        console.log('PASS: попавший между PATCH и новым токеном 401 не отменяет смену пароля');
      }finally{ack.release();await ctx.close();}
    }
    {
      const kate={id:3,username:'kate',privileges:0};
      const privateChat={...chat(7,null),type:'private'};
      let group=null, userReads=0, privateRequests=0, removeRequests=0;
      let expire=false, waitForPrivate=false;
      const oldDetail=gate(), oldDetailResponse=gate();
      const ctx=await fixture(browser,async(route,u,method)=>{
        const p=u.searchParams;
        assert.equal(route.request().headers().authorization, 'Bearer mock');
        if(u.pathname.endsWith('/users')){
          if(++userReads===1)return route.fulfill({status:409,json:{error:'users conflict'}});
          return route.fulfill({json:[user,other,kate]});
        }
        if(u.pathname.endsWith('/chats/members')){
          assert.ok(group);
          if(method==='POST'){
            assert.deepEqual(route.request().postDataJSON(),{chat_id:8,user_id:3});
            group.members.push(kate);return route.fulfill({json:{chat_id:8,user_id:3}});
          }
          assert.equal(method,'DELETE');assert.equal(p.get('chat_id'),'8');assert.equal(p.get('user_id'),'3');
          if(++removeRequests===1)return route.fulfill({status:400,json:{error:'owner cannot leave the chat; delete the chat instead'}});
          group.members=group.members.filter(m=>m.id!==3);return route.fulfill({json:{status:'removed'}});
        }
        if(u.pathname.endsWith('/chats')){
          if(expire)return route.fulfill({status:401,json:{error:'session expired'}});
          if(method==='POST'){
            const body=route.request().postDataJSON();
            if(body.type==='private'){
              assert.deepEqual(body,{type:'private',member_ids:[2]});
              return route.fulfill({status:++privateRequests===1?201:200,json:{id:7}});
            }
            assert.deepEqual(body,{type:'group',title:'Test group',member_ids:[2]});
            group={...chat(8,'Test group')};return route.fulfill({status:201,json:{id:8}});
          }
          if(p.get('id')==='7'){
            if(waitForPrivate){oldDetail.release();await oldDetailResponse.promise;}
            return route.fulfill({json:privateChat}).catch(()=>{});
          }
          if(p.get('id')==='8')return route.fulfill({json:group});
          return route.fulfill({json:[...(privateRequests?[privateChat]:[]),...(group?[group]:[])]});
        }
        if(u.pathname.endsWith('/messages'))return route.fulfill({json:[]});
        return route.fulfill({status:404,json:{error:'mock route not defined'}});
      });
      const p=await ctx.newPage();p.on('dialog',d=>d.accept());
      try{
        await p.goto(base+'#/chats');
        const people=()=>p.getByRole('button',{name:'Контакты',exact:true}).first().click();
        const picker=p.getByRole('dialog',{name:'Найти людей'});
        await people();await wait(p.getByRole('alert').getByText('users conflict'));
        assert.equal(await picker.getByText('Пользователи не найдены.').count(),0);
        await picker.getByRole('button',{name:'Повторить'}).click();
        await wait(picker.getByText('lena',{exact:true}));
        assert.equal(await picker.getByText('alexander',{exact:true}).count(),0);
        await picker.getByRole('button',{name:/lena/}).click();
        await p.waitForURL('**/#/chats/7');await wait(heading(p,'lena'));
        await p.goBack();await p.waitForURL('**/#/people');await wait(picker);
        await p.goForward();await wait(heading(p,'lena'));
        await p.reload();await wait(heading(p,'lena'));
        await people();await picker.getByRole('button',{name:/lena/}).click();await wait(heading(p,'lena'));
        assert.equal(privateRequests,2);
        console.log('PASS: Люди — 409 с текстом, повтор, исключение себя; личка — 201/200, Back/Forward и reload');

        await p.getByRole('button',{name:'Создать группу',exact:true}).click();
        const groupForm=p.getByRole('dialog',{name:'Создать группу'});
        await groupForm.getByLabel('Название группы').fill('Test group');
        await groupForm.getByRole('checkbox',{name:/lena/}).check();
        await groupForm.getByRole('button',{name:/Создать группу/}).click();
        await wait(heading(p,'Test group')); const details=p.locator('.details-panel');
        await wait(details.getByText('lena',{exact:true}));
        await wait(details.getByText(/удалите чат/));
        assert.equal(await details.getByRole('button',{name:'Выйти',exact:true}).count(),0);
        await p.locator('header').getByTitle('Добавить участника').click();
        const add=p.getByRole('dialog',{name:'Добавить участника'});
        assert.equal(await add.getByText('lena',{exact:true}).count(),0);
        await add.getByRole('button',{name:/kate/}).click();await wait(details.getByText('kate',{exact:true}));
        await details.getByRole('button',{name:'Убрать участника: kate'}).click();
        await wait(p.getByRole('alert').getByText('owner cannot leave the chat; delete the chat instead'));
        assert.equal(await details.getByText('kate',{exact:true}).count(),1);
        await details.getByRole('button',{name:'Убрать участника: kate'}).click();
        await details.getByText('kate',{exact:true}).waitFor({state:'detached'});
        console.log('PASS: группа — создание, состав, добавление, удаление и серверный текст owner/400');

        waitForPrivate=true;
        await p.locator('.chat-item').filter({hasText:'lena'}).click();await oldDetail.promise;
        await p.locator('.chat-item').filter({hasText:'Test group'}).click();await wait(heading(p,'Test group'));
        oldDetailResponse.release();await p.waitForURL('**/#/chats/8');
        assert.equal(await heading(p,'lena').count(),0);
        expire=true;await wait(p.getByRole('alert').getByText('session expired'));
        await p.waitForURL('**/#/login');assert.equal(await p.evaluate(()=>localStorage.getItem('messenger_token')),null);
        console.log('PASS: поздние детали старого чата не подменили новый; 401 завершает сессию');
      }finally{oldDetailResponse.release();await ctx.close();}
    }
    {
      const seen=gate(), reply=gate(); let requests=0;
      const ctx=await fixture(browser,async(route,u)=>{
        if(u.pathname.endsWith('/chats')){
          ++requests;seen.release();await reply.promise;
          return route.fulfill({json:[a]});
        }
        return route.fulfill({status:404,json:{error:'mock route not defined'}});
      });
      const p=await ctx.newPage();await p.clock.install();
      try{
        await p.goto(base+'#/chats');await seen.promise;
        await wait(p.getByText('Загружаем диалоги…'));
        await p.clock.runFor(6000);reply.release();
        await wait(p.locator('.chat-item').filter({hasText:'Команда А'}));assert.equal(requests,1);
        console.log('PASS: медленная загрузка списка не вытесняется фоновым опросом');
      }finally{reply.release();await ctx.close();}
    }
    {
      const seen=gate(), reply=gate();
      const newer={...changed,edited_at:'2025-01-01T13:06:00Z',text:'Следующая правка администратора'};
      let stored=original, fail=true;
      const ctx=await fixture(browser,async(route,u,method)=>{
        if(u.pathname.endsWith('/chats'))return route.fulfill({json:u.search?(u.searchParams.get('id')==='9'?a:b):[a,b]});
        if(u.pathname.endsWith('/messages')){
          if(method==='PATCH'){
            if(fail){ seen.release();await reply.promise;return route.fulfill({status:500,json:{error:'Не удалось сохранить правку'}}); }
            stored=newer;return route.fulfill({json:changed});
          }
          return route.fulfill({json:u.searchParams.get('chat_id')==='9'?[stored]:[]});
        }
        return route.fulfill({status:404,json:{error:'mock route not defined'}});
      });
      const p=await ctx.newPage();
      const edit=async()=>{
        const row=p.locator('.message-row').filter({hasText:original.text});await wait(row);
        await row.hover();await row.getByRole('button',{name:'Изменить'}).click();
        await p.getByRole('textbox',{name:'Текст сообщения'}).fill(changed.text);
        await p.getByRole('button',{name:'Сохранить'}).click();
      };
      const open=async name=>{
        await p.locator('.chat-item').filter({hasText:name}).click();await wait(heading(p,name));
      };
      try{
        await p.goto(base+'#/chats/9');await edit();await seen.promise;await open('Команда Б');
        reply.release();await wait(p.getByRole('alert').getByText('Не удалось сохранить правку'));
        assert.equal(await p.locator('.message-row').count(),0);
        await p.getByRole('button',{name:'Закрыть уведомление'}).click();
        fail=false;await open('Команда А');await edit();await wait(p.getByText(newer.text));
        assert.equal(await p.getByText('Ждём подтверждения…').count(),0);
        assert.equal(await p.getByRole('alert').count(),0);
        console.log('PASS: ошибка PATCH видна после смены чата; более свежая серверная правка подтверждается сразу');
      }finally{reply.release();await ctx.close();}
    }
    {
      for (const privileges of [0,1]) {
        const ctx=await fixture(browser,async(route,u)=>{
          if(u.pathname.endsWith('/chats'))return route.fulfill({json:u.search?a:[a]});
          if(u.pathname.endsWith('/messages'))return route.fulfill({json:[recent[0]]});
          return route.fulfill({status:404,json:{error:'mock route not defined'}});
        },true,{...user,privileges});
        const p=await ctx.newPage();await p.goto(base+'#/chats/9');
        const row=p.locator('.message-row');await wait(row);
        assert.equal(await row.getByRole('button',{name:'Изменить'}).count(),privileges);
        assert.equal(await row.getByRole('button',{name:'Удалить'}).count(),privileges);
        await ctx.close();
      }
      console.log('PASS: чужие сообщения — действия доступны только админу');
    }
  }finally{await browser.close();}
});
