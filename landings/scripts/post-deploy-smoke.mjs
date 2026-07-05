// Post-deploy smoke test for the single calendarius.app origin. Asserts both
// halves of the routing model render: the static Astro LANDING at reserved
// public paths, and the root-mounted APP shell for application deep links. A
// broken deploy (blank page, 404, wrong half served, dead worker) fails here
// before users see it. See backstage ADR 0001 / the landings worker.js.
//
// Usage: node scripts/post-deploy-smoke.mjs [baseUrl]
//   baseUrl defaults to https://calendarius.app

const base = (process.argv[2] || 'https://calendarius.app').replace(/\/$/, '');

const failures = [];
const check = (cond, msg) => {
  if (!cond) failures.push(msg);
};

async function get(path, redirect = 'follow') {
  const res = await fetch(base + path, { redirect });
  const body = res.status < 400 ? await res.text() : '';
  return { url: res.url, status: res.status, body, res };
}

// The landing home is uniquely identified by its section anchors; the app shell
// (which also mentions "Calendarius") is identified by its root marker div.
const isLanding = (b) => /id="capabilities"/.test(b) && /id="substrate"/.test(b);
const isAppShell = (b) => /id="calendarius-app"/.test(b);

console.log(`Smoke: ${base}`);

// --- Landing (reserved public paths) ---
const home = await get('/');
check(home.status === 200, `GET / → ${home.status}, want 200`);
check(isLanding(home.body), '/ should serve the Astro landing home');
for (const anchor of ['id="what"', 'id="capabilities"', 'id="substrate"', 'id="roadmap"']) {
  check(home.body.includes(anchor), `/ missing section ${anchor}`);
}
check(!isAppShell(home.body), '/ must serve the landing, not the app shell');

const privacy = await get('/en/privacy/');
check(privacy.status === 200, `GET /en/privacy/ → ${privacy.status}, want 200`);
check(/Privacy/.test(privacy.body), '/en/privacy/ missing "Privacy"');

for (const path of ['/sitemap-index.xml', '/robots.txt', '/favicon.svg']) {
  const r = await get(path);
  check(r.status === 200, `GET ${path} → ${r.status}, want 200`);
}

// --- Application (root-mounted; served the app shell) ---
for (const path of ['/login', '/my', '/space/family/x/calendar']) {
  const r = await get(path);
  check(r.status === 200, `GET ${path} → ${r.status}, want 200`);
  check(isAppShell(r.body), `${path} should serve the app shell`);
  check(!isLanding(r.body), `${path} must NOT serve the landing`);
}

// The load-bearing case: /my is an app section, NOT a locale.
const my = await get('/my/calendar');
check(isAppShell(my.body), '/my/calendar should serve the app shell, not the landing');

if (failures.length) {
  console.error(`\n❌ SMOKE FAILED (${failures.length}):`);
  failures.forEach((f) => console.error('   - ' + f));
  process.exit(1);
}
console.log('✅ SMOKE PASSED: landing + app routing serve as expected.');
