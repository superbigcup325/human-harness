const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const fs=require('node:fs');
(async()=>{
 const browser=await chromium.launch({executablePath:process.env.WB_CHROMIUM,headless:true,args:process.env.WB_DISABLE_CHROMIUM_SANDBOX==='1'?['--no-sandbox']:[]});
 const dir=process.env.WB_EVIDENCE_DIR||'ui-evidence'; fs.mkdirSync(dir,{recursive:true});
 const host=process.env.WB_BASE||'http://127.0.0.1:5176';
 const u=new URL(host);if(!['127.0.0.1','localhost','[::1]'].includes(u.hostname))throw Error('Use a loopback demo server');
 const base=host.replace(/\/$/,'')+'/app/?demo=1&view=';
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000}});
  page.setDefaultTimeout(5000);const errors=[];const apiRequests=[];page.on('pageerror',e=>errors.push(e.message));page.on('request',r=>{if(r.url().includes('/api/'))apiRequests.push(r.url());});
  const variant={records:'table',board:'.lanes .lane',desk:'.desk-panel .queue'};
  for(const [view,selector] of Object.entries(variant)){
   await page.goto(base+view);await page.locator(selector).first().waitFor();
   await page.screenshot({path:dir+'/desktop-'+view+'.png',fullPage:true});
   assert.equal(await page.locator('button[aria-pressed=true] .lucide').count(),1);
  }
  await page.goto(base+'records');await page.locator('table').waitFor();
  const search=page.getByRole('textbox',{name:'搜索工单'});await search.fill('108');assert.equal(await page.locator('tbody tr').count(),1);
  await page.getByRole('button',{name:'清空搜索'}).click();assert.equal(await page.locator('tbody tr').count(),7);
  await page.getByLabel('排序').selectOption('priority');assert.match(await page.locator('tbody tr').first().innerText(),/P1/);
  await page.getByRole('button',{name:/108 修复大图导出/}).click();await page.getByRole('heading',{name:'修复大图导出时的进度提示'}).waitFor();
  await page.getByRole('button',{name:'更新工单'}).click();await page.getByLabel('状态',{exact:true}).selectOption('done');await page.getByRole('button',{name:'保存变更'}).click();
  assert.equal(await page.locator('.detail-head .state').innerText(),'已完成');assert.match(await page.locator('.history ol').innerText(),/状态更新/);
  await page.getByRole('button',{name:'返回工单'}).click();await page.getByRole('button',{name:'新建工单'}).click();
  await page.getByRole('button',{name:'保存并预览'}).click();assert.equal(await page.getByRole('button',{name:'确认新建工单'}).count(),0);assert.match(await page.getByRole('status').innerText(),/优先级/);
  await page.getByLabel('工单标题').fill('演示入口端到端核验');await page.getByLabel('需求说明').fill('完成一条本地演示记录。');
  await page.getByLabel('优先级').selectOption('P2');await page.getByLabel('明确不限').check();await page.getByLabel('验收标准').fill('只在本页出现，零网络写入。');
  await page.getByRole('button',{name:'保存草稿'}).click();await page.getByRole('button',{name:'确认新建工单'}).click();await page.getByRole('heading',{name:'演示入口端到端核验'}).waitFor();
  assert.match(await page.locator('.detail-head').innerText(),/#109/);
  await page.getByRole('button',{name:'值班台',exact:true}).click();await page.locator('.desk-panel .queue').waitFor();assert.equal(await page.locator('.inline-detail h2').innerText(),'演示入口端到端核验');
  await page.getByLabel('当前项目',{exact:true}).selectOption('ops');await page.getByRole('heading',{name:'交付与运维'}).waitFor();await page.locator('.queue-item').first().waitFor();assert.equal(await page.locator('.queue-item').count(),2);
  assert.deepEqual(apiRequests,[],'demo must not access API');
  assert.deepEqual(errors,[]);
  await page.close();
  const mobile=await browser.newPage({viewport:{width:390,height:844},isMobile:true,deviceScaleFactor:1,hasTouch:true});
  for(const [view,selector] of Object.entries(variant)){
   await mobile.goto(base+view);await mobile.locator(selector).first().waitFor();
   await mobile.screenshot({path:dir+'/mobile-'+view+'.png',fullPage:true});
   assert.ok(await mobile.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),view+' horizontal overflow');
  }
  console.log('PASS: 3 desktop + 3 mobile captures, no horizontal overflow; query/order; detail/update/audit; required fields and explicit confirmation; project switching; offline isolation.');
 }finally{await browser.close();}
})().catch(e=>{console.error(e);process.exitCode=1;});
