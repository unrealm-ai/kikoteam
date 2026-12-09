import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import { Window } from 'happy-dom';
import { parse, compileScript } from '@vue/compiler-sfc';
import esbuild from 'esbuild';

const win = new Window({ url: 'https://kikoteam.com/login' });
for (const name of [
  'Event', 'EventTarget', 'PointerEvent', 'window', 'document', 'navigator', 'location', 'history',
  'localStorage', 'HTMLElement', 'Element', 'SVGElement', 'ShadowRoot', 'Node', 'Text', 'Comment',
  'Image', 'InputEvent', 'MouseEvent', 'KeyboardEvent', 'HTMLInputElement', 'Document',
  'MutationObserver', 'ResizeObserver', 'getComputedStyle', 'requestAnimationFrame',
  'cancelAnimationFrame', 'matchMedia',
]) {
  if (name === 'window') {
    globalThis.window = win;
  } else if (win[name] !== undefined) {
    Object.defineProperty(globalThis, name, {
      configurable: true,
      writable: true,
      value:
        typeof win[name] === 'function' &&
        ['getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame', 'matchMedia'].includes(name)
          ? win[name].bind(win)
          : win[name],
    });
  }
}

const built = await esbuild.build({
  stdin: {
    contents: `
      export { default as AuthView } from './src/direction2/views/AuthView.vue';
      export { default as Direction2App } from './src/direction2/Direction2App.vue';
      export { storePasswordCredential } from './src/direction2/utils/password-credential.ts';
      export { createApp, h, nextTick } from 'vue';
      export { NMessageProvider } from 'naive-ui';
    `,
    resolveDir: process.cwd(),
    loader: 'ts',
  },
  bundle: true,
  write: false,
  format: 'esm',
  platform: 'node',
  define: {
    'import.meta.env.VITE_PLATFORM_REAL': 'true',
    'import.meta.env.DEV': 'false',
  },
  plugins: [
    {
      name: 'vue-test',
      setup(build) {
        build.onLoad({ filter: /\.vue$/ }, async ({ path }) => {
          const { descriptor } = parse(await fs.readFile(path, 'utf8'));
          return {
            contents: compileScript(descriptor, { id: path, inlineTemplate: true }).content,
            loader: 'ts',
          };
        });
      },
    },
  ],
});

const { AuthView, Direction2App, storePasswordCredential, createApp, h, NMessageProvider, nextTick } =
  await import(`data:text/javascript;base64,${Buffer.from(built.outputFiles[0].text, 'utf8').toString('base64')}`);

const tick = async () => {
  await nextTick();
  await new Promise((resolve) => setTimeout(resolve, 40));
  await nextTick();
};

function installMockCredentialStore({ shouldReject = false } = {}) {
  const stored = [];
  class MockPasswordCredential {
    constructor(data) {
      this.type = 'password';
      this.id = data.id;
      this.password = data.password;
      this.name = data.name;
    }
  }
  const prevCtor = win.PasswordCredential;
  const prevCreds = navigator.credentials;
  win.PasswordCredential = MockPasswordCredential;
  Object.defineProperty(navigator, 'credentials', {
    configurable: true,
    value: {
      async store(cred) {
        stored.push({ id: cred.id, password: cred.password, name: cred.name });
        if (shouldReject) throw new Error('user declined');
        return cred;
      },
    },
  });
  return {
    stored,
    restore() {
      win.PasswordCredential = prevCtor;
      Object.defineProperty(navigator, 'credentials', { configurable: true, value: prevCreds });
    },
  };
}

function setInput(root, selector, value) {
  const node = root.querySelector(selector);
  assert.ok(node, `missing input ${selector}`);
  node.value = value;
  node.dispatchEvent(new win.Event('input', { bubbles: true }));
  return node;
}

test('AuthView renders Keychain/password-manager compatible form and input semantics across login, reset, and register', async () => {
  globalThis.fetch = async (url) => {
    if (String(url).endsWith('/auth/options')) {
      return Response.json({
        password_login_enabled: true,
        password_registration_enabled: true,
        email_code_enabled: true,
        registration_verification_required: false,
      });
    }
    return Response.json({});
  };

  const host = document.createElement('div');
  document.body.appendChild(host);
  const app = createApp({
    render: () => h(NMessageProvider, null, { default: () => h(AuthView) }),
  });
  app.mount(host);
  try {
    await tick();
    const loginForm = host.querySelector('form#kiko-login-form');
    assert.ok(loginForm, 'password login form should exist');
    assert.equal(loginForm.getAttribute('method'), 'post');
    assert.equal(loginForm.getAttribute('action'), '/login');

    const loginEmail = loginForm.querySelector('input#kiko-login-email');
    const loginPass = loginForm.querySelector('input#kiko-login-password');
    assert.ok(loginEmail && loginPass);
    assert.equal(loginEmail.getAttribute('type'), 'email');
    assert.equal(loginEmail.getAttribute('name'), 'username');
    assert.equal(loginEmail.getAttribute('autocomplete'), 'username');
    assert.equal(loginPass.getAttribute('type'), 'password');
    assert.equal(loginPass.getAttribute('name'), 'password');
    assert.equal(loginPass.getAttribute('autocomplete'), 'current-password');
    assert.equal(loginForm.querySelectorAll('button[type="submit"]').length, 1);

    // Switch to Forgot / Reset Password form
    const forgotBtn = [...host.querySelectorAll('button')].find((b) => b.textContent.includes('忘记密码'));
    assert.ok(forgotBtn);
    forgotBtn.click();
    await tick();
    const resetForm = host.querySelector('form#kiko-reset-password-form');
    assert.ok(resetForm);
    assert.equal(resetForm.getAttribute('method'), 'post');
    assert.equal(resetForm.querySelector('input#kiko-reset-email')?.getAttribute('autocomplete'), 'username');
    assert.equal(resetForm.querySelector('input#kiko-reset-email')?.getAttribute('name'), 'username');
    assert.equal(resetForm.querySelector('input#kiko-reset-new-password')?.getAttribute('autocomplete'), 'new-password');
    assert.equal(resetForm.querySelector('input#kiko-reset-confirm-password')?.getAttribute('autocomplete'), 'new-password');
    assert.equal(resetForm.querySelectorAll('button[type="submit"]').length, 1);

    // Switch to Register tab
    const regTab = [...host.querySelectorAll('.n-tabs-tab')].find((el) => el.textContent.includes('注册'));
    assert.ok(regTab);
    regTab.click();
    await tick();
    const regForm = host.querySelector('form#kiko-register-form');
    assert.ok(regForm);
    assert.equal(regForm.getAttribute('method'), 'post');
    assert.equal(regForm.getAttribute('action'), '/register');
    assert.equal(regForm.querySelector('input#kiko-register-name')?.getAttribute('name'), 'display_name');
    assert.equal(regForm.querySelector('input#kiko-register-name')?.getAttribute('autocomplete'), 'name');
    assert.equal(regForm.querySelector('input#kiko-register-email')?.getAttribute('name'), 'username');
    assert.equal(regForm.querySelector('input#kiko-register-email')?.getAttribute('autocomplete'), 'username');
    assert.equal(regForm.querySelector('input#kiko-register-password')?.getAttribute('name'), 'password');
    assert.equal(regForm.querySelector('input#kiko-register-password')?.getAttribute('autocomplete'), 'new-password');
    assert.equal(regForm.querySelectorAll('button[type="submit"]').length, 1);
  } finally {
    app.unmount();
    host.remove();
  }
});

test('Password login keeps inputs enabled (readonly, not disabled) during submit/2FA and stores credential only on success', async () => {
  const email = 'alice@example.test';
  const password = 'correct-horse-battery';
  const credMock = installMockCredentialStore();
  let resolveSecondLogin;
  const sessions = [];

  globalThis.fetch = async (url, init) => {
    if (String(url).endsWith('/auth/options')) {
      return Response.json({
        password_login_enabled: true,
        password_registration_enabled: true,
        email_code_enabled: true,
        registration_verification_required: false,
      });
    }
    const body = JSON.parse(init.body);
    if (body.password === 'wrong-password-123') {
      return Response.json({ error: { code: 'invalid_credentials', message: '邮箱或密码错误' } }, { status: 401 });
    }
    if (!body.code) {
      return Response.json({ challenge_id: 'ch-1', expires_at: new Date(Date.now() + 60000).toISOString(), resend_after: 60 }, { status: 202 });
    }
    return new Promise((resolve) => {
      resolveSecondLogin = () =>
        resolve(Response.json({ user: { id: 'u1', email, name: 'Alice', email_verified: true } }));
    });
  };

  const host = document.createElement('div');
  document.body.appendChild(host);
  const app = createApp({
    render: () => h(NMessageProvider, null, { default: () => h(AuthView, { onAuthenticated: (s) => sessions.push(s) }) }),
  });
  app.mount(host);
  try {
    await tick();
    const form = host.querySelector('form#kiko-login-form');
    const emailEl = setInput(form, 'input#kiko-login-email', email);
    setInput(form, 'input#kiko-login-password', 'wrong-password-123');
    form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }));
    await tick();
    assert.equal(credMock.stored.length, 0, 'failed login must not store credentials');

    const passEl = setInput(form, 'input#kiko-login-password', password);
    form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }));
    await tick();
    // During 2-step email verification, inputs are readonly (never disabled) so browsers retain form credentials.
    assert.equal(emailEl.disabled, false);
    assert.equal(emailEl.readOnly, true);
    assert.equal(passEl.disabled, false);
    assert.equal(passEl.readOnly, true);
    assert.equal(credMock.stored.length, 0);

    setInput(form, 'input#kiko-login-otp', '123456');
    form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }));
    await nextTick();
    await new Promise((r) => setTimeout(r, 20));
    assert.equal(emailEl.disabled, false, 'email input must not be disabled while submitting');
    assert.equal(passEl.disabled, false, 'password input must not be disabled while submitting');

    resolveSecondLogin();
    await tick();
    assert.equal(sessions.length, 1);
    assert.deepEqual(credMock.stored, [{ id: email, password, name: 'Alice' }]);
  } finally {
    credMock.restore();
    app.unmount();
    host.remove();
  }
});

test('Registration stores credentials when password is set, skips when passwordless, and handles rejected/missing API safely', async () => {
  const credMock = installMockCredentialStore({ shouldReject: true });
  const sessions = [];
  let requireCode = false;

  globalThis.fetch = async (url, init) => {
    if (String(url).endsWith('/auth/options')) {
      return Response.json({
        password_login_enabled: true,
        password_registration_enabled: !requireCode,
        email_code_enabled: requireCode,
        registration_verification_required: requireCode,
      });
    }
    const body = JSON.parse(init.body);
    return Response.json({ user: { id: 'u-new', email: body.email, name: body.name, email_verified: requireCode } }, { status: 201 });
  };

  // 1) Password registration stores credential and does NOT fail even when navigator.credentials.store rejects.
  const host1 = document.createElement('div');
  document.body.appendChild(host1);
  const app1 = createApp({
    render: () => h(NMessageProvider, null, { default: () => h(AuthView, { initialTab: 'register', onAuthenticated: (s) => sessions.push(s) }) }),
  });
  app1.mount(host1);
  try {
    await tick();
    const form = host1.querySelector('form#kiko-register-form');
    setInput(form, 'input#kiko-register-name', 'Bob');
    setInput(form, 'input#kiko-register-email', 'bob@example.test');
    setInput(form, 'input#kiko-register-password', 'strong-pass-1234');
    form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }));
    await tick();
    assert.equal(sessions.length, 1, 'auth must still succeed if credential store rejects');
    assert.deepEqual(credMock.stored, [{ id: 'bob@example.test', password: 'strong-pass-1234', name: 'Bob' }]);
  } finally {
    app1.unmount();
    host1.remove();
  }

  // 2) Code-only registration without password does NOT call store().
  requireCode = true;
  credMock.stored.length = 0;
  const host2 = document.createElement('div');
  document.body.appendChild(host2);
  const app2 = createApp({
    render: () => h(NMessageProvider, null, { default: () => h(AuthView, { initialTab: 'register', onAuthenticated: (s) => sessions.push(s) }) }),
  });
  app2.mount(host2);
  try {
    await tick();
    const form = host2.querySelector('form#kiko-register-form');
    setInput(form, 'input#kiko-register-name', 'Carol');
    setInput(form, 'input#kiko-register-email', 'carol@example.test');
    setInput(form, 'input#kiko-register-otp', '654321');
    form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }));
    await tick();
    assert.equal(sessions.length, 2);
    assert.equal(credMock.stored.length, 0, 'passwordless code registration must not store empty credential');
  } finally {
    credMock.restore();
    app2.unmount();
    host2.remove();
  }

  // 3) Missing PasswordCredential constructor safely no-ops (Safari/Firefox/HTTP).
  await assert.doesNotReject(() => storePasswordCredential('no-api@example.test', 'strong-pass-1234', 'NoAPI'));
});

test('Reset password stores updated credentials via Credential Management API', async () => {
  const credMock = installMockCredentialStore();
  globalThis.fetch = async (url) => {
    if (String(url).endsWith('/auth/options')) {
      return Response.json({
        password_login_enabled: true,
        password_registration_enabled: true,
        email_code_enabled: true,
        registration_verification_required: false,
      });
    }
    return Response.json({ email: 'reset@example.test' });
  };

  const host = document.createElement('div');
  document.body.appendChild(host);
  const app = createApp({
    render: () => h(NMessageProvider, null, { default: () => h(AuthView, { initialMethod: 'forgot' }) }),
  });
  app.mount(host);
  try {
    await tick();
    const form = host.querySelector('form#kiko-reset-password-form');
    setInput(form, 'input#kiko-reset-email', 'reset@example.test');
    setInput(form, 'input#kiko-reset-otp', '987654');
    setInput(form, 'input#kiko-reset-new-password', 'new-secret-pass-99');
    setInput(form, 'input#kiko-reset-confirm-password', 'new-secret-pass-99');
    form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }));
    await tick();
    assert.deepEqual(credMock.stored, [{ id: 'reset@example.test', password: 'new-secret-pass-99', name: undefined }]);
    assert.ok(host.querySelector('form#kiko-login-form'), 'should return to password login form after reset');
  } finally {
    credMock.restore();
    app.unmount();
    host.remove();
  }
});

test('Direction2App triggers forward history.pushState transition after active login from /login', async () => {
  win.history.replaceState(null, '', '/login');
  const pushCalls = [];
  const origPushState = win.history.pushState.bind(win.history);
  win.history.pushState = (state, title, url) => {
    pushCalls.push(String(url));
    return origPushState(state, title, url);
  };

  let signedIn = false;
  globalThis.fetch = async (url, init) => {
    const s = String(url);
    if (s.endsWith('/me')) {
      if (!signedIn) return Response.json({ error: { code: 'unauthenticated', message: 'unauthenticated' } }, { status: 401 });
      return Response.json({
        user: { id: 'u1', name: 'Demo', email: 'demo@example.test', email_verified: true },
        workspaces: [{ id: 'ws1', name: 'Main Space', description: '', role: 'owner', version: 1 }],
      });
    }
    if (s.endsWith('/auth/options')) {
      return Response.json({ password_login_enabled: true, password_registration_enabled: true, email_code_enabled: false, registration_verification_required: false });
    }
    if (s.endsWith('/auth/sessions') && init?.method === 'POST') {
      signedIn = true;
      return Response.json({
        user: { id: 'u1', name: 'Demo', email: 'demo@example.test', email_verified: true },
        workspaces: [{ id: 'ws1', name: 'Main Space', description: '', role: 'owner', version: 1 }],
      });
    }
    if (s.includes('/workspaces?')) {
      return Response.json({ items: [{ id: 'ws1', name: 'Main Space', description: '', role: 'owner', version: 1 }], total: 1, page: 1, page_size: 50 });
    }
    if (s.includes('/assistant')) return Response.json({ pending: false });
    if (s.includes('/human-requests/summary')) return Response.json({ pending_count: 0 });
    if (s.includes('/referral-settings')) return Response.json({ enabled: false, version: 0 });
    return Response.json({ items: [], total: 0 });
  };

  const host = document.createElement('div');
  document.body.appendChild(host);
  const app = createApp({ render: () => h(Direction2App) });
  app.mount(host);
  try {
    await tick();
    const form = host.querySelector('form#kiko-login-form');
    assert.ok(form, 'Direction2App should show login form');
    setInput(form, 'input#kiko-login-email', 'demo@example.test');
    setInput(form, 'input#kiko-login-password', 'valid-pass-12345');
    form.dispatchEvent(new win.Event('submit', { bubbles: true, cancelable: true }));
    await tick();
    await tick();
    assert.equal(win.location.pathname, '/');
    assert.ok(pushCalls.some((u) => u.startsWith('/')), `expected forward history.pushState on active login, got: ${JSON.stringify(pushCalls)}`);
  } finally {
    win.history.pushState = origPushState;
    app.unmount();
    host.remove();
  }
});
