import assert from 'node:assert/strict';
import {writeFile} from 'node:fs/promises';

// Read-only HTTP inspection: no browser, DOM execution or user session.
// Checks the emitted bootstrap/container dependency graph and JSX factories.
const args=new Map();for(let n=2;n<process.argv.length;n+=2)args.set(process.argv[n],process.argv[n+1]);
const checks=[];
async function javascript(url){
  const response=await fetch(url,{headers:{Origin:'http://localhost:3001'},signal:AbortSignal.timeout(5000)});
  assert.equal(response.status,200,`missing dependency ${url}`);
  assert.match(response.headers.get('content-type')||'',/javascript/,`dependency returned non-JavaScript ${url}`);
  return {body:await response.text(),cors:response.headers.get('access-control-allow-origin')};
}
for(const [port,name] of [[3001,'shell'],[3002,'workspace'],[3003,'interview']]){
  const base=`http://localhost:${port}`;
  const entryURL=name==='shell'?`${base}/static/js/index.js`:`${base}/remoteEntry.js`;
  const entry=await javascript(entryURL);
  assert.ok(!entry.body.includes('lazy-compilation-proxy'),`${name} still serves a lazy Federation bootstrap`);
  if(name!=='shell'){
    assert.ok(!entry.body.includes('// webpack/runtime/startup_chunk_dependencies'),`${name} container still depends on separate initial HTML chunks`);
    assert.ok(entry.cors==='http://localhost:3001'||entry.cors==='*',`${name} does not allow shell assets`);
    assert.ok(entry.body.includes('"./App"'),`${name} has no App exposure`);
  }
  const dependencies=[...new Set([...entry.body.matchAll(/__webpack_require__\.e\("([^"]+)"\)/g)].map(match=>match[1]).filter(id=>!id.startsWith('webpack_')))];
  assert.ok(dependencies.length>0,`${name} has no compiled dependencies`);
  const assets=await Promise.all(dependencies.map(async id=>({id,...await javascript(`${base}/static/js/async/${id}.js`)})));
  const jsx=assets.filter(asset=>/react\/jsx-dev-runtime\.js"\s*\(/.test(asset.body)).map(asset=>asset.id);
  assert.ok(jsx.length>0,`${name} JSX runtime factory is absent from its reachable dependencies`);
  checks.push({name,entry:entryURL,dependencies:assets.length,jsxRuntimeFactories:jsx,status:'passed'});
}
for(const port of [3001,3004]){
 const response=await fetch(`http://localhost:${port}/api/v1/health`,{signal:AbortSignal.timeout(5000)});
 assert.equal(response.status,200);assert.equal((await response.json()).storage,'mysql');
 checks.push({name:`same-origin API proxy ${port}`,status:'passed'});
}
const result={status:'passed',completedAt:new Date().toISOString(),scope:'Read-only local HTTP assets, dependency availability, JSX module factories and same-origin API proxy. No browser execution, rendering or end-user flow acceptance.',checks};
if(args.get('--output'))await writeFile(args.get('--output'),JSON.stringify(result,null,2)+'\n');
console.log(JSON.stringify(result,null,2));
