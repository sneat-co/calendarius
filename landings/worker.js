// Edge router for the single calendarius.app origin.
//
//   reserved public path -> landing (static asset, or its own 404)
//   everything else       -> root-mounted app shell (index.app.html)
//
// The landing owns `/` (index.html); the Calendarius app is mounted at the root
// and its shell is stored as index.app.html so the two never collide. See
// backstage ADR 0001 and sneat-libs docs/extension-standards/routing-and-deployment.md.
//
// Canonical reserved-path contract: @sneat/core reserved-public-path.ts. Inlined
// here to keep this Worker dependency-free — KEEP IN SYNC with that source.

// Locale codes whose /{locale}/* subtree is landing content. Explicit list, NOT
// "any two-letter segment": /my (the personal dashboard) is also two letters and
// must stay an application route.
const RESERVED_LOCALES = ['en'];

function isReservedPublicPath(pathname) {
  let p = pathname || '/';
  if (p.length > 1 && p.endsWith('/')) p = p.replace(/\/+$/, '') || '/';
  if (p === '/') return true;
  if (RESERVED_LOCALES.includes(p.split('/')[1])) return true;
  if (p === '/static' || p.startsWith('/static/')) return true;
  if (p === '/.well-known' || p.startsWith('/.well-known/')) return true;
  if (p === '/robots.txt') return true;
  if (/^\/sitemap[-\w]*\.xml$/.test(p)) return true;
  if (p === '/favicon.ico' || p === '/favicon.svg') return true;
  if (p === '/manifest.webmanifest') return true;
  return false;
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const p = url.pathname;

    // www -> apex (calendarius.app is the single canonical host). 301 preserves
    // path + query. Attached via a `www.*` zone route (not a 2nd custom domain,
    // so no duplicate content is served). The zone Redirect Rule alternative
    // needs a Zone:DNS:Edit / Rulesets token this deploy token lacks.
    if (url.hostname.startsWith('www.')) {
      url.hostname = url.hostname.slice(4);
      return Response.redirect(url.toString(), 301);
    }

    // Legacy flat landing pages moved under /{locale}/* -> permanent redirect
    // (without this they'd fall through to the app shell).
    if (p === '/privacy' || p === '/privacy/') {
      url.pathname = '/en/privacy';
      return Response.redirect(url.toString(), 301);
    }

    // Serve a matching static asset: landing pages + the app shell's assets.
    const res = await env.ASSETS.fetch(request);
    if (res.status !== 404) return res;

    // Asset miss. Reserved public space never falls back to the app shell — a
    // missing landing page or static file 404s as itself.
    if (isReservedPublicPath(p)) return res;

    // Application deep link (e.g. /my, /login, /space/...) -> serve the app
    // shell so the client can take over. Fetch the shell and return it as 200
    // under the REQUESTED url — following any html_handling redirect (Cloudflare
    // Assets rewrites `/index.app.html` -> `/index.app`) so the deep link keeps
    // its URL instead of bouncing the browser to the shell path.
    const shellUrl = new URL('/index.app.html', url.origin);
    let shell = await env.ASSETS.fetch(new Request(shellUrl, request));
    if (shell.status >= 301 && shell.status <= 308) {
      const loc = shell.headers.get('location');
      if (loc) {
        shell = await env.ASSETS.fetch(
          new Request(new URL(loc, url.origin), request),
        );
      }
    }
    return new Response(shell.body, { status: 200, headers: shell.headers });
  },
};
