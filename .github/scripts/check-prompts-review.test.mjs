import { strict as assert } from 'node:assert';
import { spawn } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import {
  CODEOWNERS_PATH,
  PROTECTED_EXACT_PATHS,
  classifyOwner,
  collectProtectedFiles,
  compileCodeownersPattern,
  computeReviewerStates,
  evaluatePromptsReview,
  formatReport,
  githubApiPaginate,
  isProtectedPath,
  loadAuthoritativeCodeowners,
  matchCodeownersRule,
  parseCodeowners,
  parseNextLink,
} from './check-prompts-review.mjs';

const REPO_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const SAMPLE_CODEOWNERS = `
# Prompt contracts and gate files
/contracts/prompts/ @harryharrygo @youzaiAGI @EricTaoAI @litetaotao
/.github/CODEOWNERS @harryharrygo @youzaiAGI @EricTaoAI @litetaotao
/.github/workflows/prompts-review.yml @harryharrygo @youzaiAGI @EricTaoAI @litetaotao
/.github/scripts/check-prompts-review.mjs @harryharrygo @youzaiAGI @EricTaoAI @litetaotao
/.github/scripts/check-prompts-review.test.mjs @harryharrygo @youzaiAGI @EricTaoAI @litetaotao
`;

const HEAD_SHA = '1111111222222233333334444444555555566666';
const OLD_SHA = 'aaaaaaa000000000000000000000000000000000';

function makePR(overrides = {}) {
  return {
    number: 42,
    state: 'open',
    user: { login: 'contributor', type: 'User' },
    head: { sha: HEAD_SHA },
    base: { ref: 'main', sha: 'bbbbbbb000000000000000000000000000000000' },
    changed_files: 1,
    ...overrides,
  };
}

function makeReview(login, state, overrides = {}) {
  return {
    id: 1,
    state,
    commit_id: HEAD_SHA,
    submitted_at: '2026-12-08T10:00:00Z',
    user: { login, type: 'User' },
    ...overrides,
  };
}

test('repository .github/CODEOWNERS covers contracts/prompts/ and every gate file with individual owners', () => {
  const content = readFileSync(resolve(REPO_ROOT, CODEOWNERS_PATH), 'utf8');
  const rules = parseCodeowners(content);
  const samplePaths = [
    'contracts/prompts/README.md',
    'contracts/prompts/prompts.go',
    'contracts/prompts/render.go',
    'contracts/prompts/input/batch.md',
    'contracts/prompts/session/chat-policy.gotmpl',
    'contracts/prompts/turn/chat-system-reminder.gotmpl',
    ...[...PROTECTED_EXACT_PATHS].filter((p) => p !== 'contracts/prompts'),
  ];

  for (const filePath of samplePaths) {
    const matched = matchCodeownersRule(filePath, rules);
    assert.ok(matched, `Expected a CODEOWNERS rule matching ${filePath}`);
    const individualOwners = matched.owners
      .map(classifyOwner)
      .filter((owner) => owner.kind === 'user');
    assert.ok(
      individualOwners.length >= 2,
      `Expected at least 2 individual @username owners for ${filePath} so owner-authored PRs can be reviewed by another owner`,
    );
  }
});

test('isProtectedPath and collectProtectedFiles handle directories, exact files, prefixes, and renames', () => {
  assert.equal(isProtectedPath('contracts/prompts/input/batch.md'), true);
  assert.equal(isProtectedPath('./contracts/prompts/prompts.go'), true);
  assert.equal(isProtectedPath('/contracts/prompts/session/chat-policy.gotmpl'), true);
  assert.equal(isProtectedPath('contracts/prompts-extra/batch.md'), false);
  assert.equal(isProtectedPath('backend/contracts/prompts/foo.md'), false);
  assert.equal(isProtectedPath('.github/CODEOWNERS'), true);
  assert.equal(isProtectedPath('.github/CODEOWNERS.bak'), false);
  assert.equal(isProtectedPath('.github/workflows/prompts-review.yml'), true);
  assert.equal(isProtectedPath('.github/workflows/lint.yml'), false);

  const collected = collectProtectedFiles([
    { filename: 'backend/main.go', status: 'modified' },
    {
      filename: 'docs/moved.md',
      previous_filename: 'contracts/prompts/turn/chat-system-reminder.gotmpl',
      status: 'renamed',
    },
    {
      filename: 'contracts/prompts/session/new.md',
      previous_filename: 'contracts/prompts/session/old.md',
      status: 'renamed',
    },
  ]);
  assert.deepEqual(collected, [
    'contracts/prompts/session/new.md',
    'contracts/prompts/session/old.md',
    'contracts/prompts/turn/chat-system-reminder.gotmpl',
  ]);
});

test('parseCodeowners strips comments, supports escaped spaces, and keeps empty reset rules', () => {
  const rules = parseCodeowners(`
    # full line comment
    /contracts/prompts/ @harryharrygo @EricTaoAI # inline comment
    /path\\ with\\ space/file.md @youzaiAGI
    !ignored/negation.md @litetaotao
    /contracts/prompts/unowned.md
  `);
  assert.deepEqual(rules, [
    { lineNumber: 3, pattern: '/contracts/prompts/', owners: ['@harryharrygo', '@EricTaoAI'] },
    { lineNumber: 4, pattern: '/path with space/file.md', owners: ['@youzaiAGI'] },
    { lineNumber: 6, pattern: '/contracts/prompts/unowned.md', owners: [] },
  ]);
});

test('compileCodeownersPattern follows GitHub CODEOWNERS matching rules', () => {
  const dirAnchored = compileCodeownersPattern('/contracts/prompts/');
  assert.equal(dirAnchored('contracts/prompts/README.md'), true);
  assert.equal(dirAnchored('contracts/prompts/input/batch.md'), true);
  assert.equal(dirAnchored('contracts/prompts2/a.md'), false);
  assert.equal(dirAnchored('sub/contracts/prompts/a.md'), false);

  const directChildren = compileCodeownersPattern('/contracts/prompts/*');
  assert.equal(directChildren('contracts/prompts/README.md'), true);
  assert.equal(directChildren('contracts/prompts/input/batch.md'), false);

  const recursiveGlob = compileCodeownersPattern('/contracts/prompts/**/*.md');
  assert.equal(recursiveGlob('contracts/prompts/README.md'), true);
  assert.equal(recursiveGlob('contracts/prompts/input/batch.md'), true);
  assert.equal(recursiveGlob('contracts/prompts/a/b/c.md'), true);
  assert.equal(recursiveGlob('contracts/prompts/prompts.go'), false);

  const globalDefault = compileCodeownersPattern('*');
  assert.equal(globalDefault('README.md'), true);
  assert.equal(globalDefault('contracts/prompts/input/batch.md'), true);
});

test('passes immediately when no protected files changed', () => {
  const result = evaluatePromptsReview({
    pullRequest: makePR({ changed_files: 2 }),
    files: [
      { filename: 'backend/main.go', status: 'modified' },
      { filename: 'web/src/App.vue', status: 'modified' },
    ],
    reviews: [],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(result.ok, true);
  assert.equal(result.reason, 'no_protected_changes');
  assert.match(formatReport(result), /PASSED/);
});

test('skips closed pull requests cleanly', () => {
  const result = evaluatePromptsReview({
    pullRequest: makePR({ state: 'closed' }),
    files: [{ filename: 'contracts/prompts/session/chat-policy.gotmpl', status: 'modified' }],
    reviews: [],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(result.ok, true);
  assert.equal(result.reason, 'pr_not_open');
});

test('blocks prompt changes without CODEOWNERS approval and passes once a human owner approves HEAD', () => {
  const files = [{ filename: 'contracts/prompts/session/chat-policy.gotmpl', status: 'modified' }];

  const blocked = evaluatePromptsReview({
    pullRequest: makePR(),
    files,
    reviews: [makeReview('non-owner', 'APPROVED')],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(blocked.ok, false);
  assert.equal(blocked.reason, 'approval_required');
  assert.match(formatReport(blocked), /APPROVAL REQUIRED/);

  // Case-insensitive username match should pass.
  const approved = evaluatePromptsReview({
    pullRequest: makePR(),
    files,
    reviews: [makeReview('erictaoai', 'APPROVED')],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(approved.ok, true);
  assert.equal(approved.reason, 'approved');
  assert.match(formatReport(approved), /@erictaoai/);
});

test('requires another CODEOWNER when a CODEOWNER opens the PR', () => {
  const files = [{ filename: 'contracts/prompts/input/batch.md', status: 'modified' }];

  const selfOnly = evaluatePromptsReview({
    pullRequest: makePR({ user: { login: 'harryharrygo', type: 'User' } }),
    files,
    reviews: [makeReview('harryharrygo', 'APPROVED')],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(selfOnly.ok, false);
  assert.equal(selfOnly.groupResults[0].selfReviewIgnored, true);
  assert.deepEqual(selfOnly.groupResults[0].eligibleOwners, [
    '@youzaiAGI',
    '@EricTaoAI',
    '@litetaotao',
  ]);

  const peerApproved = evaluatePromptsReview({
    pullRequest: makePR({ user: { login: 'harryharrygo', type: 'User' } }),
    files,
    reviews: [makeReview('litetaotao', 'APPROVED')],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(peerApproved.ok, true);
});

test('rejects stale approvals, dismissed approvals, bot approvals, and unresolved CHANGES_REQUESTED', () => {
  const files = [{ filename: 'contracts/prompts/turn/chat-system-reminder.gotmpl', status: 'modified' }];

  const stale = evaluatePromptsReview({
    pullRequest: makePR(),
    files,
    reviews: [makeReview('youzaiAGI', 'APPROVED', { commit_id: OLD_SHA })],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(stale.ok, false);
  assert.equal(stale.groupResults[0].staleApprovals.length, 1);

  const dismissed = evaluatePromptsReview({
    pullRequest: makePR(),
    files,
    reviews: [makeReview('youzaiAGI', 'DISMISSED')],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(dismissed.ok, false);
  assert.equal(dismissed.groupResults[0].dismissedBy.length, 1);

  const botApproval = evaluatePromptsReview({
    pullRequest: makePR(),
    files,
    reviews: [
      makeReview('EricTaoAI', 'APPROVED', { user: { login: 'EricTaoAI', type: 'Bot' } }),
    ],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(botApproval.ok, false);
  assert.equal(botApproval.groupResults[0].nonHumanReviews.length, 1);

  const conflict = evaluatePromptsReview({
    pullRequest: makePR(),
    files,
    reviews: [
      makeReview('EricTaoAI', 'APPROVED', { id: 1, submitted_at: '2026-12-08T10:00:00Z' }),
      makeReview('harryharrygo', 'CHANGES_REQUESTED', {
        id: 2,
        submitted_at: '2026-12-08T10:05:00Z',
      }),
    ],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(conflict.ok, false);
  assert.equal(conflict.groupResults[0].changesRequestedBy.length, 1);

  // Dismissing the blocking CHANGES_REQUESTED allows the valid approval to pass.
  const conflictCleared = evaluatePromptsReview({
    pullRequest: makePR(),
    files,
    reviews: [
      makeReview('EricTaoAI', 'APPROVED', { id: 1, submitted_at: '2026-12-08T10:00:00Z' }),
      makeReview('harryharrygo', 'DISMISSED', {
        id: 2,
        submitted_at: '2026-12-08T10:05:00Z',
      }),
    ],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(conflictCleared.ok, true);
});

test('COMMENTED review does not revoke an existing APPROVED review, while CHANGES_REQUESTED does', () => {
  const statesWithComment = computeReviewerStates([
    makeReview('EricTaoAI', 'COMMENTED', { id: 2, submitted_at: '2026-12-08T10:10:00Z' }),
    makeReview('EricTaoAI', 'APPROVED', { id: 1, submitted_at: '2026-12-08T10:00:00Z' }),
  ]);
  assert.equal(statesWithComment.get('erictaoai')?.state, 'APPROVED');

  const statesWithRevoke = computeReviewerStates([
    makeReview('EricTaoAI', 'APPROVED', { id: 1, submitted_at: '2026-12-08T10:00:00Z' }),
    makeReview('EricTaoAI', 'CHANGES_REQUESTED', {
      id: 2,
      submitted_at: '2026-12-08T10:10:00Z',
    }),
  ]);
  assert.equal(statesWithRevoke.get('erictaoai')?.state, 'CHANGES_REQUESTED');
});

test('enforces last-matching rule per file and fails closed on empty reset or team-only owners', () => {
  const customCodeowners = `
/contracts/prompts/ @harryharrygo @EricTaoAI
/contracts/prompts/session/ @youzaiAGI
/contracts/prompts/turn/unowned.md
`;
  const splitFiles = [
    { filename: 'contracts/prompts/input/batch.md', status: 'modified' },
    { filename: 'contracts/prompts/session/chat-policy.gotmpl', status: 'modified' },
  ];
  const partial = evaluatePromptsReview({
    pullRequest: makePR({ changed_files: 2 }),
    files: splitFiles,
    reviews: [makeReview('EricTaoAI', 'APPROVED')],
    codeownersContent: customCodeowners,
  });
  assert.equal(partial.ok, false);

  const full = evaluatePromptsReview({
    pullRequest: makePR({ changed_files: 2 }),
    files: splitFiles,
    reviews: [makeReview('EricTaoAI', 'APPROVED'), makeReview('youzaiAGI', 'APPROVED')],
    codeownersContent: customCodeowners,
  });
  assert.equal(full.ok, true);

  const unowned = evaluatePromptsReview({
    pullRequest: makePR(),
    files: [{ filename: 'contracts/prompts/turn/unowned.md', status: 'modified' }],
    reviews: [makeReview('EricTaoAI', 'APPROVED')],
    codeownersContent: customCodeowners,
  });
  assert.equal(unowned.ok, false);

  const teamOnly = evaluatePromptsReview({
    pullRequest: makePR(),
    files: [{ filename: 'contracts/prompts/input/batch.md', status: 'modified' }],
    reviews: [makeReview('EricTaoAI', 'APPROVED')],
    codeownersContent: '/contracts/prompts/ @unrealm-ai/prompt-reviewers\n',
  });
  assert.equal(teamOnly.ok, false);
  assert.match(formatReport(teamOnly), /cannot expand organization team membership/);
});

test('fails closed when GitHub changed-files list is truncated or CODEOWNERS is missing', () => {
  const truncated = evaluatePromptsReview({
    pullRequest: makePR({ changed_files: 3005 }),
    files: [{ filename: 'backend/main.go', status: 'modified' }],
    reviews: [],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(truncated.ok, false);
  assert.equal(truncated.truncatedFiles, true);

  const truncatedApproved = evaluatePromptsReview({
    pullRequest: makePR({ changed_files: 3005 }),
    files: [{ filename: 'backend/main.go', status: 'modified' }],
    reviews: [makeReview('litetaotao', 'APPROVED')],
    codeownersContent: SAMPLE_CODEOWNERS,
  });
  assert.equal(truncatedApproved.ok, true);

  const missing = evaluatePromptsReview({
    pullRequest: makePR(),
    files: [{ filename: 'contracts/prompts/README.md', status: 'modified' }],
    reviews: [makeReview('litetaotao', 'APPROVED')],
    codeownersContent: null,
  });
  assert.equal(missing.ok, false);
  assert.equal(missing.reason, 'missing_codeowners');
});

test('protects review-gate files themselves and ignores unrelated CODEOWNERS rules', () => {
  const codeownersWithWeb = `${SAMPLE_CODEOWNERS}\n/web/ @someoneelse\n`;
  const webOnly = evaluatePromptsReview({
    pullRequest: makePR(),
    files: [{ filename: 'web/src/main.ts', status: 'modified' }],
    reviews: [],
    codeownersContent: codeownersWithWeb,
  });
  assert.equal(webOnly.ok, true);

  for (const gateFile of [
    '.github/CODEOWNERS',
    '.github/workflows/prompts-review.yml',
    '.github/scripts/check-prompts-review.mjs',
    '.github/scripts/check-prompts-review.test.mjs',
  ]) {
    const blocked = evaluatePromptsReview({
      pullRequest: makePR(),
      files: [{ filename: gateFile, status: 'modified' }],
      reviews: [],
      codeownersContent: SAMPLE_CODEOWNERS,
    });
    assert.equal(blocked.ok, false, `Expected ${gateFile} to require CODEOWNERS approval`);
  }
});

test('parseNextLink and githubApiPaginate follow pagination and retry transient 503 once', async () => {
  assert.equal(
    parseNextLink(
      '<https://api.github.com/repos/o/r/pulls/1/files?page=2>; rel="next", <https://api.github.com/repos/o/r/pulls/1/files?page=3>; rel="last"',
    ),
    'https://api.github.com/repos/o/r/pulls/1/files?page=2',
  );
  assert.equal(parseNextLink('<https://api.github.com/x?page=1>; rel="prev"'), null);

  let page1Calls = 0;
  const fakeFetch = async (url) => {
    if (url.endsWith('page=1')) {
      page1Calls += 1;
      if (page1Calls === 1) {
        return new Response('busy', { status: 503 });
      }
      return new Response(JSON.stringify([{ filename: 'a.go' }]), {
        status: 200,
        headers: { link: '<https://api.github.com/items?page=2>; rel="next"' },
      });
    }
    return new Response(JSON.stringify([{ filename: 'b.go' }]), { status: 200 });
  };

  const items = await githubApiPaginate('https://api.github.com/items?page=1', 'token', fakeFetch);
  assert.equal(page1Calls, 2);
  assert.deepEqual(items, [{ filename: 'a.go' }, { filename: 'b.go' }]);
});

test('loadAuthoritativeCodeowners prefers base branch and only falls back on bootstrap PR 404', async () => {
  const baseEncoded = Buffer.from('/contracts/prompts/ @harryharrygo\n', 'utf8').toString('base64');
  let requestedUrl = '';
  const fromBase = await loadAuthoritativeCodeowners({
    apiBase: 'https://api.github.com',
    repository: 'unrealm-ai/kikoteam',
    pullRequest: makePR(),
    files: [{ filename: '.github/CODEOWNERS', status: 'modified' }],
    token: 'token',
    workspaceDir: REPO_ROOT,
    fetchImpl: async (url) => {
      requestedUrl = url;
      return new Response(JSON.stringify({ encoding: 'base64', content: baseEncoded }), {
        status: 200,
      });
    },
  });
  assert.match(requestedUrl, /ref=refs%2Fheads%2Fmain$/);
  assert.equal(fromBase.content, '/contracts/prompts/ @harryharrygo\n');
  assert.equal(fromBase.source, 'refs/heads/main:.github/CODEOWNERS');

  const bootstrap = await loadAuthoritativeCodeowners({
    apiBase: 'https://api.github.com',
    repository: 'unrealm-ai/kikoteam',
    pullRequest: makePR(),
    files: [{ filename: '.github/CODEOWNERS', status: 'added' }],
    token: 'token',
    workspaceDir: REPO_ROOT,
    fetchImpl: async () => new Response('Not Found', { status: 404 }),
  });
  assert.ok(bootstrap.content && bootstrap.content.includes('@harryharrygo'));
  assert.match(bootstrap.source, /^bootstrap\(/);

  const missingOnBaseWithoutAdd = await loadAuthoritativeCodeowners({
    apiBase: 'https://api.github.com',
    repository: 'unrealm-ai/kikoteam',
    pullRequest: makePR(),
    files: [{ filename: 'contracts/prompts/README.md', status: 'modified' }],
    token: 'token',
    workspaceDir: REPO_ROOT,
    fetchImpl: async () => new Response('Not Found', { status: 404 }),
  });
  assert.equal(missingOnBaseWithoutAdd.content, null);
});

test('CLI exits 1 without approval, exits 0 after peer CODEOWNER approval, and writes GITHUB_STEP_SUMMARY', async () => {
  const scriptPath = resolve(REPO_ROOT, '.github/scripts/check-prompts-review.mjs');
  const codeownersBase64 = Buffer.from(SAMPLE_CODEOWNERS, 'utf8').toString('base64');
  let currentReviews = [];

  const server = createServer((req, res) => {
    res.setHeader('content-type', 'application/json');
    if (req.url === '/repos/unrealm-ai/kikoteam/pulls/99') {
      res.end(
        JSON.stringify(
          makePR({
            number: 99,
            user: { login: 'harryharrygo', type: 'User' },
            changed_files: 1,
          }),
        ),
      );
      return;
    }
    if (req.url === '/repos/unrealm-ai/kikoteam/pulls/99/files?per_page=100') {
      res.end(
        JSON.stringify([
          { filename: 'contracts/prompts/session/chat-policy.gotmpl', status: 'modified' },
        ]),
      );
      return;
    }
    if (req.url === '/repos/unrealm-ai/kikoteam/pulls/99/reviews?per_page=100') {
      res.end(JSON.stringify(currentReviews));
      return;
    }
    if (
      req.url ===
      '/repos/unrealm-ai/kikoteam/contents/.github/CODEOWNERS?ref=refs%2Fheads%2Fmain'
    ) {
      res.end(JSON.stringify({ encoding: 'base64', content: codeownersBase64 }));
      return;
    }
    res.statusCode = 404;
    res.end(JSON.stringify({ message: 'Not Found' }));
  });

  await new Promise((resolveListen) => server.listen(0, '127.0.0.1', resolveListen));
  const address = server.address();
  const apiBase = `http://127.0.0.1:${address.port}`;
  const tempDir = mkdtempSync(join(tmpdir(), 'kiko-prompts-review-'));
  const eventPath = join(tempDir, 'event.json');
  const summaryPath = join(tempDir, 'summary.md');
  writeFileSync(eventPath, JSON.stringify({ pull_request: { number: 99 } }), 'utf8');

  try {
    const runCli = () => {
      writeFileSync(summaryPath, '', 'utf8');
      return new Promise((resolveRun, rejectRun) => {
        const child = spawn(process.execPath, [scriptPath], {
          cwd: REPO_ROOT,
          stdio: ['ignore', 'pipe', 'pipe'],
          env: {
            ...process.env,
            GITHUB_TOKEN: 'placeholder-test-token',
            GITHUB_REPOSITORY: 'unrealm-ai/kikoteam',
            GITHUB_API_URL: apiBase,
            GITHUB_EVENT_PATH: eventPath,
            GITHUB_STEP_SUMMARY: summaryPath,
          },
        });
        let stdout = '';
        let stderr = '';
        child.stdout.on('data', (chunk) => {
          stdout += chunk;
        });
        child.stderr.on('data', (chunk) => {
          stderr += chunk;
        });
        child.on('error', rejectRun);
        child.on('close', (status) => resolveRun({ status, stdout, stderr }));
      });
    };

    const blocked = await runCli();
    assert.equal(blocked.status, 1);
    assert.match(blocked.stdout, /APPROVAL REQUIRED/);
    assert.match(readFileSync(summaryPath, 'utf8'), /@EricTaoAI/);

    currentReviews = [makeReview('EricTaoAI', 'APPROVED')];
    const approved = await runCli();
    assert.equal(approved.status, 0);
    assert.match(approved.stdout, /PASSED/);
    assert.match(readFileSync(summaryPath, 'utf8'), /@EricTaoAI/);
  } finally {
    rmSync(tempDir, { recursive: true, force: true });
    await new Promise((resolveClose) => server.close(resolveClose));
  }
});
