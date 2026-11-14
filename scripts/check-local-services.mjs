import {existsSync} from 'node:fs';
import {resolve} from 'node:path';

const root=resolve(import.meta.dirname,'..');
if(existsSync(resolve(root,'.env')))process.loadEnvFile(resolve(root,'.env'));
const targets=[
  `${process.env.GO_API_URL||'http://127.0.0.1:8080'}/api/v1/health`,
  `http://127.0.0.1:${process.env.BFF_PORT||3000}/health`,
  'http://localhost:3001/',
  'http://localhost:3004/',
];
const checks=await Promise.allSettled(targets.map(async url=>(await fetch(url,{signal:AbortSignal.timeout(1500)})).ok));
process.exitCode=checks.every(result=>result.status==='fulfilled'&&result.value)?0:1;
