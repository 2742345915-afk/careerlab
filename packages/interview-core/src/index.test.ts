import {test} from 'node:test';import assert from 'node:assert/strict';import {assistanceAllowed,roundReferenceScore} from './index.ts';
test('T04 正式模式不暴露提示或参考答案',()=>{assert.equal(assistanceAllowed('FORMAL','REFERENCE'),false);assert.equal(assistanceAllowed('TRAINING','REFERENCE'),true);});
test('参考分明确十进制半入规则',()=>{assert.equal(roundReferenceScore(7849),78);assert.equal(roundReferenceScore(7850),79);});
