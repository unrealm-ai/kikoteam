import { appendFileSync, existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

export const CODEOWNERS_PATH = '.github/CODEOWNERS';
export const PROTECTED_DIR_PREFIXES = ['contracts/prompts/'];
export const PROTECTED_EXACT_PATHS = new Set([
  'contracts/prompts',
  CODEOWNERS_PATH,
  '.github/workflows/prompts-review.yml',
  '.github/scripts/check-prompts-review.mjs',
  '.github/scripts/check-prompts-review.test.mjs',
]);

const DECISIVE_REVIEW_STATES = new Set(['APPROVED', 'CHANGES_REQUESTED', 'DISMISSED']);
const USER_OWNER_RE = /^@[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$/;
const TEAM_OWNER_RE = /^@[A-Za-z0-9-]+\/[A-Za-z0-9._-]+$/;
const RETRYABLE_STATUSES = new Set([502, 503, 504]);
const REQUEST_TIMEOUT_MS = 15_000;
const RETRY_DELAY_MS = 1_000;

export function normalizeRepoPath(rawPath) {
  if (typeof rawPath !== 'string') {
    return '';
  }
  return rawPath.trim().replace(/^(?:\.\/|\/)+/, '');
}

export function isProtectedPath(rawPath) {
  const normalized = normalizeRepoPath(rawPath);
  if (!normalized) {
    return false;
  }
  if (PROTECTED_EXACT_PATHS.has(normalized)) {
    return true;
  }
  return PROTECTED_DIR_PREFIXES.some((prefix) => normalized.startsWith(prefix));
}

export function collectProtectedFiles(files) {
  const matched = new Set();
  for (const file of files) {
    if (!file || typeof file !== 'object') {
      continue;
    }
    if (isProtectedPath(file.filename)) {
      matched.add(normalizeRepoPath(file.filename));
    }
    if (isProtectedPath(file.previous_filename)) {
      matched.add(normalizeRepoPath(file.previous_filename));
    }
  }
  return [...matched].sort();
}

function tokenizeCodeownersLine(line) {
  const trimmed = line.trimStart();
  if (!trimmed || trimmed.startsWith('#')) {
    return [];
  }
  const tokens = [];
  let current = '';
  let inEscape = false;
  for (let i = 0; i < trimmed.length; i += 1) {
    const ch = trimmed[i];
    if (inEscape) {
      current += ch;
      inEscape = false;
      continue;
    }
    if (ch === '\\') {
      inEscape = true;
      continue;
    }
    if (ch === '#' && current === '') {
      break;
    }
    if (ch === ' ' || ch === '\t') {
      if (current !== '') {
        tokens.push(current);
        current = '';
      }
      continue;
    }
    current += ch;
  }
  if (inEscape) {
    current += '\\';
  }
  if (current !== '') {
    tokens.push(current);
  }
  return tokens;
}

export function parseCodeowners(content) {
  const rules = [];
  const lines = String(content).split(/\r?\n/);
  for (let idx = 0; idx < lines.length; idx += 1) {
    const tokens = tokenizeCodeownersLine(lines[idx]);
    if (tokens.length === 0) {
      continue;
    }
    const [pattern, ...owners] = tokens;
    if (pattern.startsWith('!')) {
      // GitHub CODEOWNERS does not support negation patterns.
      continue;
    }
    rules.push({
      lineNumber: idx + 1,
      pattern,
      owners,
    });
  }
  return rules;
}

export function classifyOwner(rawOwner) {
  const owner = String(rawOwner).trim();
  if (USER_OWNER_RE.test(owner)) {
    const login = owner.slice(1);
    return {
      kind: 'user',
      raw: owner,
      login,
      loginLower: login.toLowerCase(),
    };
  }
  if (TEAM_OWNER_RE.test(owner)) {
    return { kind: 'team', raw: owner };
  }
  return { kind: 'unsupported', raw: owner };
}

function escapeRegexChar(ch) {
  return ch.replace(/[.+^${}()|[\]\\]/g, '\\$&');
}

function globToRegexSource(glob) {
  let out = '';
  let i = 0;
  while (i < glob.length) {
    if (glob.startsWith('/**/', i)) {
      out += '(?:/|/.+/)';
      i += 4;
      continue;
    }
    if (i === 0 && glob.startsWith('**/')) {
      out += '(?:.+/)?';
      i += 3;
      continue;
    }
    if (glob.startsWith('/**', i) && i + 3 === glob.length) {
      out += '/.+';
      i += 3;
      continue;
    }
    if (glob.startsWith('**', i)) {
      out += '.*';
      i += 2;
      continue;
    }
    const ch = glob[i];
    if (ch === '*') {
      out += '[^/]*';
    } else if (ch === '?') {
      out += '[^/]';
    } else {
      out += escapeRegexChar(ch);
    }
    i += 1;
  }
  return out;
}

export function compileCodeownersPattern(pattern) {
  if (typeof pattern !== 'string' || pattern.length === 0 || pattern.startsWith('!')) {
    return () => false;
  }
  if (pattern === '/') {
    return () => false;
  }
  const isDirOnly = pattern.endsWith('/');
  const body = isDirOnly ? pattern.slice(0, -1) : pattern;
  const hasLeadingSlash = body.startsWith('/');
  const clean = hasLeadingSlash ? body.slice(1) : body;
  if (!clean) {
    return () => false;
  }

  const isAnchored = hasLeadingSlash || clean.includes('/');
  const prefix = isAnchored ? '^' : '(?:^|/)';
  const source = globToRegexSource(clean);

  let suffix;
  if (isDirOnly) {
    suffix = '/.+$';
  } else if (clean === '**' || clean.endsWith('/**')) {
    suffix = '$';
  } else {
    const lastSegment = clean.slice(clean.lastIndexOf('/') + 1);
    if (lastSegment.includes('*') || lastSegment.includes('?')) {
      suffix = '$';
    } else {
      suffix = '(?=$|/.+$)';
    }
  }

  const regex = new RegExp(`${prefix}${source}${suffix}`);
  return (filePath) => regex.test(normalizeRepoPath(filePath));
}

export function matchCodeownersRule(filePath, rules) {
  const normalized = normalizeRepoPath(filePath);
  if (!normalized) {
    return null;
  }
  let matched = null;
  for (const rule of rules) {
    const matcher = rule._matcher ?? compileCodeownersPattern(rule.pattern);
    if (matcher(normalized)) {
      matched = rule;
    }
  }
  return matched;
}

function isHumanReviewer(user) {
  if (!user || typeof user !== 'object' || typeof user.login !== 'string' || !user.login) {
    return false;
  }
  if (user.type !== 'User') {
    return false;
  }
  return !user.login.toLowerCase().endsWith('[bot]');
}

function reviewSortKey(review) {
  const ts = review.submitted_at ? Date.parse(review.submitted_at) : Number.NaN;
  return {
    time: Number.isFinite(ts) ? ts : 0,
    id: Number.isFinite(Number(review.id)) ? Number(review.id) : 0,
  };
}

export function computeReviewerStates(reviews) {
  const ordered = [...reviews]
    .filter((review) => review && review.user && typeof review.user.login === 'string' && review.user.login)
    .sort((a, b) => {
      const ka = reviewSortKey(a);
      const kb = reviewSortKey(b);
      if (ka.time !== kb.time) {
        return ka.time - kb.time;
      }
      return ka.id - kb.id;
    });

  const states = new Map();
  for (const review of ordered) {
    const state = String(review.state || '').toUpperCase();
    if (!DECISIVE_REVIEW_STATES.has(state)) {
      // Ignore COMMENTED and PENDING reviews so comments never clear an
      // existing APPROVED or CHANGES_REQUESTED state.
      continue;
    }
    const login = review.user.login;
    states.set(login.toLowerCase(), {
      login,
      userType: review.user.type || 'Unknown',
      isHuman: isHumanReviewer(review.user),
      state,
      commitId: review.commit_id || '',
      submittedAt: review.submitted_at || '',
    });
  }
  return states;
}

function shortSha(sha) {
  return typeof sha === 'string' && sha.length > 7 ? sha.slice(0, 7) : sha || 'unknown';
}

export function evaluatePromptsReview({
  pullRequest,
  files,
  reviews,
  codeownersContent,
  codeownersSource = CODEOWNERS_PATH,
}) {
  const prNumber = pullRequest?.number ?? null;
  const prState = String(pullRequest?.state || 'open').toLowerCase();
  const prAuthor = pullRequest?.user?.login || '';
  const authorLower = prAuthor.toLowerCase();
  const headSha = pullRequest?.head?.sha || '';

  if (prState !== 'open') {
    return {
      ok: true,
      reason: 'pr_not_open',
      prNumber,
      prAuthor,
      headSha,
      codeownersSource,
      protectedFiles: [],
      truncatedFiles: false,
      groupResults: [],
    };
  }

  const protectedFiles = collectProtectedFiles(files);
  const changedFilesTotal = Number.isInteger(pullRequest?.changed_files)
    ? pullRequest.changed_files
    : files.length;
  const truncatedFiles = changedFilesTotal > files.length;

  if (protectedFiles.length === 0 && !truncatedFiles) {
    return {
      ok: true,
      reason: 'no_protected_changes',
      prNumber,
      prAuthor,
      headSha,
      codeownersSource,
      protectedFiles: [],
      truncatedFiles: false,
      groupResults: [],
    };
  }

  if (typeof codeownersContent !== 'string') {
    return {
      ok: false,
      reason: 'missing_codeowners',
      prNumber,
      prAuthor,
      headSha,
      codeownersSource,
      protectedFiles,
      truncatedFiles,
      changedFilesTotal,
      inspectedFilesCount: files.length,
      groupResults: [],
    };
  }

  const rules = parseCodeowners(codeownersContent).map((rule) => ({
    ...rule,
    _matcher: compileCodeownersPattern(rule.pattern),
  }));
  const reviewerStates = computeReviewerStates(reviews);

  const pathsToCheck =
    protectedFiles.length > 0 ? protectedFiles : ['contracts/prompts/__truncated_pr_files__'];

  const grouped = new Map();
  for (const filePath of pathsToCheck) {
    const rule = matchCodeownersRule(filePath, rules);
    const key = rule ? `${rule.lineNumber}:${rule.pattern}` : '__unmatched__';
    let entry = grouped.get(key);
    if (!entry) {
      entry = { rule, files: [] };
      grouped.set(key, entry);
    }
    entry.files.push(filePath);
  }

  const groupResults = [];
  for (const { rule, files: groupFiles } of grouped.values()) {
    const displayFiles = groupFiles.map((f) =>
      f === 'contracts/prompts/__truncated_pr_files__'
        ? `contracts/prompts/ (unverified: PR reports ${changedFilesTotal} changed files, API returned ${files.length})`
        : f,
    );

    if (!rule || rule.owners.length === 0) {
      groupResults.push({
        ok: false,
        rulePattern: rule ? rule.pattern : null,
        lineNumber: rule ? rule.lineNumber : null,
        files: displayFiles,
        userOwners: [],
        eligibleOwners: [],
        teamOwners: [],
        unsupportedOwners: [],
        approvedBy: [],
        changesRequestedBy: [],
        staleApprovals: [],
        dismissedBy: [],
        nonHumanReviews: [],
        selfReviewIgnored: false,
        failureReasons: [
          rule
            ? `Matched CODEOWNERS rule "${rule.pattern}" (line ${rule.lineNumber}) has no owners configured.`
            : 'No CODEOWNERS rule matches these protected paths.',
        ],
      });
      continue;
    }

    const classified = rule.owners.map(classifyOwner);
    const userOwners = [];
    const seenUsers = new Set();
    const teamOwners = [];
    const unsupportedOwners = [];
    for (const item of classified) {
      if (item.kind === 'user') {
        if (!seenUsers.has(item.loginLower)) {
          seenUsers.add(item.loginLower);
          userOwners.push(item);
        }
      } else if (item.kind === 'team') {
        teamOwners.push(item.raw);
      } else {
        unsupportedOwners.push(item.raw);
      }
    }

    const eligibleOwners = userOwners.filter((owner) => owner.loginLower !== authorLower);
    const approvedBy = [];
    const changesRequestedBy = [];
    const staleApprovals = [];
    const dismissedBy = [];
    const nonHumanReviews = [];
    let selfReviewIgnored = false;

    for (const owner of userOwners) {
      const reviewState = reviewerStates.get(owner.loginLower);
      if (!reviewState) {
        continue;
      }
      if (owner.loginLower === authorLower) {
        selfReviewIgnored = true;
        continue;
      }
      if (!reviewState.isHuman) {
        nonHumanReviews.push({
          owner: `@${reviewState.login}`,
          userType: reviewState.userType,
          state: reviewState.state,
        });
        continue;
      }
      if (reviewState.state === 'CHANGES_REQUESTED') {
        changesRequestedBy.push({
          owner: `@${reviewState.login}`,
          commitId: reviewState.commitId,
        });
      } else if (reviewState.state === 'APPROVED') {
        if (headSha && reviewState.commitId === headSha) {
          approvedBy.push({
            owner: `@${reviewState.login}`,
            commitId: reviewState.commitId,
            submittedAt: reviewState.submittedAt,
          });
        } else {
          staleApprovals.push({
            owner: `@${reviewState.login}`,
            commitId: reviewState.commitId,
          });
        }
      } else if (reviewState.state === 'DISMISSED') {
        dismissedBy.push({
          owner: `@${reviewState.login}`,
          commitId: reviewState.commitId,
        });
      }
    }

    const failureReasons = [];
    if (changesRequestedBy.length > 0) {
      failureReasons.push(
        `Unresolved CHANGES_REQUESTED review from ${changesRequestedBy.map((r) => r.owner).join(', ')}.`,
      );
    }
    if (approvedBy.length === 0) {
      if (eligibleOwners.length === 0) {
        if (teamOwners.length > 0) {
          failureReasons.push(
            `Only team owners (${teamOwners.join(', ')}) are eligible, and the default GITHUB_TOKEN cannot expand organization team membership. List individual @username code owners in ${CODEOWNERS_PATH}.`,
          );
        } else if (userOwners.length > 0 && prAuthor) {
          failureReasons.push(
            `PR author @${prAuthor} is the only listed individual code owner; another human code owner is required to approve.`,
          );
        } else {
          failureReasons.push(`No eligible individual code owner found in ${CODEOWNERS_PATH}.`);
        }
      } else if (staleApprovals.length > 0) {
        failureReasons.push(
          `Existing approval(s) are stale for HEAD ${shortSha(headSha)}: ${staleApprovals.map((r) => `${r.owner} (${shortSha(r.commitId)})`).join(', ')}. Please re-approve the latest commit.`,
        );
      } else {
        failureReasons.push(
          `Awaiting manual APPROVED review on commit ${shortSha(headSha)} from one of: ${eligibleOwners.map((o) => o.raw).join(', ')}.`,
        );
      }
    }
    if (nonHumanReviews.length > 0 && approvedBy.length === 0) {
      failureReasons.push(
        `Ignored non-human review(s): ${nonHumanReviews.map((r) => `${r.owner} (${r.userType})`).join(', ')}.`,
      );
    }
    if (selfReviewIgnored && approvedBy.length === 0) {
      failureReasons.push(`Ignored self-review from PR author @${prAuthor}.`);
    }
    if (unsupportedOwners.length > 0 && approvedBy.length === 0) {
      failureReasons.push(
        `Unsupported CODEOWNERS entries (use @username): ${unsupportedOwners.join(', ')}.`,
      );
    }

    groupResults.push({
      ok: changesRequestedBy.length === 0 && approvedBy.length > 0,
      rulePattern: rule.pattern,
      lineNumber: rule.lineNumber,
      files: displayFiles,
      userOwners: userOwners.map((o) => o.raw),
      eligibleOwners: eligibleOwners.map((o) => o.raw),
      teamOwners,
      unsupportedOwners,
      approvedBy,
      changesRequestedBy,
      staleApprovals,
      dismissedBy,
      nonHumanReviews,
      selfReviewIgnored,
      failureReasons,
    });
  }

  const ok = groupResults.every((group) => group.ok);
  return {
    ok,
    reason: ok ? 'approved' : 'approval_required',
    prNumber,
    prAuthor,
    headSha,
    codeownersSource,
    protectedFiles,
    truncatedFiles,
    changedFilesTotal,
    inspectedFilesCount: files.length,
    groupResults,
  };
}

export function formatReport(result) {
  const lines = [];
  const header = result.ok
    ? '## Prompts CODEOWNERS review: PASSED'
    : '## Prompts CODEOWNERS review: APPROVAL REQUIRED';
  lines.push(header);
  lines.push('');

  if (result.reason === 'pr_not_open') {
    lines.push(`PR #${result.prNumber ?? '?'} is not open; skipping prompts review gate.`);
    return `${lines.join('\n')}\n`;
  }

  if (result.reason === 'no_protected_changes') {
    lines.push('No files under `contracts/prompts/` or review-gate configurations were modified.');
    return `${lines.join('\n')}\n`;
  }

  lines.push(`- **PR**: #${result.prNumber ?? '?'} (author: ${result.prAuthor ? `@${result.prAuthor}` : 'unknown'})`);
  lines.push(`- **HEAD commit**: \`${shortSha(result.headSha)}\``);
  lines.push(`- **CODEOWNERS source**: \`${result.codeownersSource}\``);

  if (result.truncatedFiles) {
    lines.push(
      `- **Warning**: PR changed-file list was truncated by GitHub API (${result.inspectedFilesCount}/${result.changedFilesTotal}); requiring CODEOWNERS approval as fail-closed protection.`,
    );
  }

  if (result.reason === 'missing_codeowners') {
    lines.push('');
    lines.push(
      `Protected paths changed, but \`${CODEOWNERS_PATH}\` could not be found on the base branch.`,
    );
    for (const file of result.protectedFiles) {
      lines.push(`- \`${file}\``);
    }
    return `${lines.join('\n')}\n`;
  }

  for (const group of result.groupResults) {
    lines.push('');
    const ruleLabel = group.rulePattern
      ? `\`${group.rulePattern}\` (line ${group.lineNumber})`
      : 'unmatched';
    lines.push(`### Rule ${ruleLabel} — ${group.ok ? 'PASSED' : 'BLOCKED'}`);
    lines.push('Protected files:');
    for (const file of group.files) {
      lines.push(`- \`${file}\``);
    }
    if (group.eligibleOwners.length > 0) {
      lines.push(`- **Eligible reviewers**: ${group.eligibleOwners.join(', ')}`);
    }
    if (group.approvedBy.length > 0) {
      lines.push(
        `- **Approved on HEAD**: ${group.approvedBy.map((r) => `${r.owner} (\`${shortSha(r.commitId)}\`)`).join(', ')}`,
      );
    }
    if (group.staleApprovals.length > 0) {
      lines.push(
        `- **Stale approvals**: ${group.staleApprovals.map((r) => `${r.owner} (\`${shortSha(r.commitId)}\`)`).join(', ')}`,
      );
    }
    if (group.changesRequestedBy.length > 0) {
      lines.push(
        `- **Changes requested**: ${group.changesRequestedBy.map((r) => r.owner).join(', ')}`,
      );
    }
    if (group.dismissedBy.length > 0) {
      lines.push(`- **Dismissed reviews**: ${group.dismissedBy.map((r) => r.owner).join(', ')}`);
    }
    if (group.teamOwners.length > 0) {
      lines.push(
        `- **Note (team owners not expanded with default GITHUB_TOKEN)**: ${group.teamOwners.join(', ')}`,
      );
    }
    for (const reason of group.failureReasons) {
      lines.push(`- **Action needed**: ${reason}`);
    }
  }

  return `${lines.join('\n')}\n`;
}

export function parseNextLink(linkHeader) {
  if (!linkHeader || typeof linkHeader !== 'string') {
    return null;
  }
  const match = linkHeader.match(/<([^>]+)>;\s*rel="next"/i);
  return match ? match[1] : null;
}

async function fetchJsonWithRetry(url, headers, fetchImpl = fetch) {
  let attempt = 0;
  while (true) {
    attempt += 1;
    const response = await fetchImpl(url, {
      headers,
      signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    });
    if (RETRYABLE_STATUSES.has(response.status) && attempt === 1) {
      await new Promise((resolveDelay) => setTimeout(resolveDelay, RETRY_DELAY_MS));
      continue;
    }
    const text = await response.text();
    let json = null;
    if (text) {
      try {
        json = JSON.parse(text);
      } catch {
        json = null;
      }
    }
    return { response, json, text };
  }
}

export async function githubApiGet(url, token, fetchImpl = fetch) {
  const headers = {
    Accept: 'application/vnd.github+json',
    Authorization: `Bearer ${token}`,
    'X-GitHub-Api-Version': '2022-11-28',
    'User-Agent': 'kikoteam-prompts-review-gate',
  };
  return fetchJsonWithRetry(url, headers, fetchImpl);
}

export async function githubApiPaginate(initialUrl, token, fetchImpl = fetch) {
  const items = [];
  const visited = new Set();
  let nextUrl = initialUrl;
  while (nextUrl) {
    if (visited.has(nextUrl)) {
      throw new Error(`Pagination loop detected at ${nextUrl}`);
    }
    visited.add(nextUrl);
    const { response, json, text } = await githubApiGet(nextUrl, token, fetchImpl);
    if (!response.ok) {
      throw new Error(
        `GitHub API request failed (${response.status}) for ${nextUrl}: ${text.slice(0, 300)}`,
      );
    }
    if (!Array.isArray(json)) {
      throw new Error(`Expected array response from ${nextUrl}`);
    }
    items.push(...json);
    nextUrl = parseNextLink(response.headers.get('link'));
  }
  return items;
}

export async function loadAuthoritativeCodeowners({
  apiBase,
  repository,
  pullRequest,
  files,
  token,
  workspaceDir = process.cwd(),
  fetchImpl = fetch,
}) {
  const baseRef = pullRequest?.base?.ref
    ? `refs/heads/${pullRequest.base.ref}`
    : pullRequest?.base?.sha;
  if (!baseRef) {
    throw new Error('Pull request metadata is missing base ref and sha.');
  }

  const contentUrl = `${apiBase}/repos/${repository}/contents/${CODEOWNERS_PATH}?ref=${encodeURIComponent(baseRef)}`;
  const { response, json, text } = await githubApiGet(contentUrl, token, fetchImpl);

  if (response.ok) {
    if (!json || typeof json.content !== 'string' || json.encoding !== 'base64') {
      throw new Error(`Unexpected response format reading ${CODEOWNERS_PATH} at ${baseRef}.`);
    }
    return {
      content: Buffer.from(json.content, 'base64').toString('utf8'),
      source: `${baseRef}:${CODEOWNERS_PATH}`,
    };
  }

  if (response.status !== 404) {
    throw new Error(
      `Failed to read ${CODEOWNERS_PATH} at ${baseRef} (${response.status}): ${text.slice(0, 300)}`,
    );
  }

  // Only when the base branch does not yet have .github/CODEOWNERS (bootstrap PR
  // introducing the file), fall back to the local checkout copy while still
  // requiring manual approval from a listed non-author owner.
  const introducesCodeowners = files.some(
    (file) =>
      normalizeRepoPath(file?.filename) === CODEOWNERS_PATH &&
      (file.status === 'added' || file.status === 'renamed'),
  );
  const localPath = resolve(workspaceDir, CODEOWNERS_PATH);
  if (introducesCodeowners && existsSync(localPath)) {
    return {
      content: readFileSync(localPath, 'utf8'),
      source: `bootstrap(${shortSha(pullRequest?.head?.sha)}):${CODEOWNERS_PATH} (absent on ${baseRef})`,
    };
  }

  return {
    content: null,
    source: `${baseRef}:${CODEOWNERS_PATH} (missing)`,
  };
}

function writeStepSummary(summaryPath, markdown) {
  if (!summaryPath) {
    return;
  }
  appendFileSync(summaryPath, markdown, 'utf8');
}

async function main() {
  const token = process.env.GITHUB_TOKEN;
  const repository = process.env.GITHUB_REPOSITORY;
  const eventPath = process.env.GITHUB_EVENT_PATH;
  const apiBase = (process.env.GITHUB_API_URL || 'https://api.github.com').replace(/\/+$/, '');
  const summaryPath = process.env.GITHUB_STEP_SUMMARY || '';

  if (!token) {
    throw new Error('GITHUB_TOKEN is required.');
  }
  if (!repository || !repository.includes('/')) {
    throw new Error('GITHUB_REPOSITORY must be set to "owner/repo".');
  }
  if (!eventPath) {
    throw new Error('GITHUB_EVENT_PATH is required.');
  }

  const eventPayload = JSON.parse(readFileSync(eventPath, 'utf8'));
  const prNumber = eventPayload?.pull_request?.number;
  if (!Number.isInteger(prNumber) || prNumber <= 0) {
    throw new Error('Event payload does not include a valid pull_request.number.');
  }

  const prUrl = `${apiBase}/repos/${repository}/pulls/${prNumber}`;
  const { response: prRes, json: pullRequest, text: prText } = await githubApiGet(prUrl, token);
  if (!prRes.ok || !pullRequest) {
    throw new Error(`Failed to fetch PR #${prNumber} (${prRes.status}): ${prText.slice(0, 300)}`);
  }

  let files = [];
  let reviews = [];
  let codeowners = { content: null, source: CODEOWNERS_PATH };
  if (String(pullRequest.state || '').toLowerCase() === 'open') {
    files = await githubApiPaginate(
      `${apiBase}/repos/${repository}/pulls/${prNumber}/files?per_page=100`,
      token,
    );
    const protectedFiles = collectProtectedFiles(files);
    const changedFilesTotal = Number.isInteger(pullRequest.changed_files)
      ? pullRequest.changed_files
      : files.length;
    const truncatedFiles = changedFilesTotal > files.length;

    if (protectedFiles.length > 0 || truncatedFiles) {
      [reviews, codeowners] = await Promise.all([
        githubApiPaginate(
          `${apiBase}/repos/${repository}/pulls/${prNumber}/reviews?per_page=100`,
          token,
        ),
        loadAuthoritativeCodeowners({
          apiBase,
          repository,
          pullRequest,
          files,
          token,
        }),
      ]);
    }
  }

  const result = evaluatePromptsReview({
    pullRequest,
    files,
    reviews,
    codeownersContent: codeowners.content,
    codeownersSource: codeowners.source,
  });

  const report = formatReport(result);
  process.stdout.write(report);
  writeStepSummary(summaryPath, report);

  if (!result.ok) {
    process.exitCode = 1;
  }
}

const isDirectRun =
  process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href;
if (isDirectRun) {
  main().catch((err) => {
    const message = err instanceof Error ? err.message : String(err);
    process.stderr.write(`Prompts CODEOWNERS review error: ${message}\n`);
    writeStepSummary(
      process.env.GITHUB_STEP_SUMMARY || '',
      `## Prompts CODEOWNERS review: ERROR\n\n\`${message}\`\n`,
    );
    process.exitCode = 1;
  });
}
