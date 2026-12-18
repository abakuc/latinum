const {chromium}=require('playwright-core')
const assert=require('node:assert/strict')
const {pathToFileURL}=require('node:url')
;(async()=>{
  const browser=await chromium.launch({executablePath:process.env.CHROME_BIN})
  try{
    const page=await browser.newPage({offline:true})
    const errors=[]
    page.on('pageerror',e=>errors.push(String(e)))
    await page.goto(pathToFileURL(process.argv[2]).href)
    await page.waitForFunction(()=>document.querySelector('#decision').textContent.includes('BLOCK'),null,{timeout:6000})
      .catch(e=>{throw Error(errors.join(',')+e)})
    assert.match(await page.textContent('#decision'),/supported synthetic/)
    await page.click('#invalid')
    assert.match(await page.textContent('#split'),/70 still held/)
    assert.match(await page.textContent('#challenge'),/withinHold = no.*stays in held/)
    await page.click('#valid')
    assert.match(await page.textContent('#split'),/45 released/)
    assert.equal(await page.locator('#lesson option').count(),48)
    let challenges=0
    for(let i=0;i<48;i++){
      await page.selectOption('#lesson',String(i))
      const rule=(await page.locator('#lesson option:checked').textContent()).split(' · ')[1]
      assert((await page.textContent('#source')).includes('rule '+rule+' {'))
      for(const option of await page.locator('#guard option').allTextContents()){
        await page.selectOption('#guard',option)
        assert((await page.textContent('#challenge')).includes(option+' = no'))
        challenges++
      }
    }
    assert.equal(challenges,58)
    for(const scope of ['changed','expired']){
      await page.selectOption('#scope',scope)
      assert.match(await page.textContent('#decision'),/BLOCK.*reassess/)
      assert.match(await page.textContent('#reason'),scope==='changed'?/software/:/validity/)
    }
    await page.setViewportSize({width:375,height:812})
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth),375)
    assert.deepEqual(errors,[])
    console.log('48 rules, 58 challenges, two captures and three offline OCAF assessments checked')
  }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})
