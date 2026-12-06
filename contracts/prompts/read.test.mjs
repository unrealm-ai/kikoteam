import { strict as assert } from 'node:assert';
import { test } from 'node:test';
import { readPrompt } from './read.mjs';

test('strips author notes but preserves bytes, and substitutes employee values exactly once', () => {
  assert.equal(readPrompt('session/employee-role', { employee_role: '"岗位 {{employee_name}}\\n次行"' }), '职责 "岗位 {{employee_name}}\\n次行"');
  assert.match(readPrompt('turn/capability-unavailable', { problems_json: '[]' }), /^\nSome configured capabilities .*: \[\]\n$/);
  assert.throws(() => readPrompt('session/employee-role'), /Missing prompt value employee_role/);
});
