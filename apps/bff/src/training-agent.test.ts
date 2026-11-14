import {test} from 'node:test';
import assert from 'node:assert/strict';
import {clarificationInput,ClarificationOutput,assistTraining} from './training-agent.ts';
test('clarification model input excludes answers, sources, memory and prior assistance',()=>{
 const input=clarificationInput({interview:{turns:[{text:'private answer'}],assistance:[{text:'reference answer'}]},question:{id:'q',text:'平均还是最坏复杂度？',evidenceIds:['private']},resume:'private',memory:['private'],allowedEvidenceIds:['private']});
 assert.deepEqual(input,{question:{id:'q',text:'平均还是最坏复杂度？'},allowedEvidenceIds:['q']});
 assert.equal(ClarificationOutput.safeParse({text:'x'.repeat(1201),evidenceIds:[]}).success,false);
});
test('formal mode cannot invoke hints or reference generation',async()=>{
 for(const kind of ['HINT','REFERENCE','FEEDBACK']) await assert.rejects(assistTraining({interview:{mode:'FORMAL'}},'r',kind),/FORMAL_MODE_RESTRICTION/);
});
