#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';
import {writeArtifact} from './lib/artifacts.mjs';
import {summarizeStyle} from './lib/style-review.mjs';

try {
  const [dir,scoresFile,...rest]=process.argv.slice(2);
  if (!dir||!scoresFile||rest.length) throw Error('Usage: node evals/score-style.mjs RUN_DIR STYLE_SCORES.json');
  const read=file=>JSON.parse(fs.readFileSync(path.join(dir,file),'utf8'));
  const design=read('design.json');
  if (design.mode!=='live') throw Error('Naturalness review requires real model replies, not scripted replay');
  const summary=read('summary.json');
  const naturalness=summarizeStyle({profiles:design.profiles.map(p=>p.id),
    review:read('style-review.json'),mapping:read('private-review-key.json'),
    scores:JSON.parse(fs.readFileSync(scoresFile,'utf8'))});
  const reviewed={...summary,naturalness:{...naturalness,rubricHash:design.naturalnessRubricHash??null}};
  writeArtifact(dir,'summary-reviewed.json',reviewed);
  console.log(JSON.stringify(reviewed,null,2));
} catch (error) {
  console.error('style review: '+(error instanceof SyntaxError?'invalid JSON':error.message));
  process.exitCode=1;
}
