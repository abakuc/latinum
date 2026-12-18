// Assemble one offline file from the public contract, conformance cases and pinned OCAF checkout.
import {readFileSync,writeFileSync} from 'node:fs';
import {createHash} from 'node:crypto';
import assert from 'node:assert/strict';
import {join} from 'node:path';
const [ocaf,out]=process.argv.slice(2);
const read=p=>readFileSync(p,'utf8');
const pinned=(path,digest)=>{
  const bytes=readFileSync(path);
  assert.equal(createHash('sha256').update(bytes).digest('hex'),digest,path);
  return bytes;
};
const fixture=(name,digest)=>pinned(join(ocaf,'examples/latinum-'+name+'.json'),digest).toString();
const profile=pinned(join(ocaf,'demo/profile.mjs'),'b3f7ef70fd82f36fd94cce94a331d3f05995d33fead81b24ac53a5902301bdc8').toString();
assert(!/<\/script/i.test(profile));
const data={
  wasm:pinned(join(ocaf,'demo/control.wasm'),'28d1e9671e33f5639ba693cd9181f536acc3b84910b2d61f917d194bbf960fbd').toString('base64'),
  license:read(join(ocaf,'LICENSE')),
  packet:fixture('recovery','ac7b92a4ed9dc61471f3709dbdcd23b8be6bf0d31960e8a1f1d6108a859d6580'),
  current:JSON.parse(fixture('context','001f4a039cad4c163fcb0603bab1e4a32f606d8a67cb97af7baea62e65a82ecc')),
  changed:JSON.parse(fixture('changed','1b838cb591b4c25e71b7293556112057c293607854efeca16b138c9d882877dd')),
  cases:JSON.parse(read('conformance/tigerlings.json')),models:{}
};
const manifest=JSON.parse(read('proofs/tigerlings.json'));
assert.equal(manifest.length,12);
assert.equal(data.cases.length,48);
for(const model of manifest){
  const slug=model.name.slice('latinum-'.length);
  const source=pinned(model.source,model.source_sha256.slice(7)).toString();
  const rows=data.cases.filter(c=>c.model===slug);
  assert.deepEqual(rows.map(c=>c.rule).sort(),Object.keys(model.required_yes).sort());
  for(const row of rows){
    assert.deepEqual(row.inputs,model.required_yes[row.rule]);
    assert.equal(row.from,model.required_state[row.rule].stage);
    assert(source.split('rule '+row.rule+' {')[1].split('}')[0].includes('ensures: item.stage = '+row.to+'\n'));
  }
  data.models[slug]=source;
}
assert.deepEqual([...new Set(data.cases.flatMap(c=>c.exercises))].sort(),
  Array.from({length:34},(_,i)=>String(i).padStart(3,'0')));
const page=read('showcase/template.html')
  .replace('/*PROFILE*/',()=>profile)
  .replace('/*DATA*/',()=>JSON.stringify(data).replaceAll('<','\\u003c'));
writeFileSync(out,page);
