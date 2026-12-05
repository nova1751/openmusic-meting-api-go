// Mode B: Minimal Cloudflare Worker edge proxy for sitegateway
// Configure Worker secret: MUSIC_ORIGIN_KEY (must match MUSIC_ORIGIN_SECRET on origin)
// Optional Worker variable: ORIGIN_URL (e.g. "https://origin.example.com")

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.pathname !== '/api' && url.pathname !== '/health') {
      return new Response('Not Found', { status: 404 });
    }

    const headers = new Headers(request.headers);
    headers.set('X-Music-Origin-Key', env.MUSIC_ORIGIN_KEY || '');

    const upstreamURL = env.ORIGIN_URL ? new URL(url.pathname + url.search, env.ORIGIN_URL) : url;
    const response = await fetch(upstreamURL.toString(), {
      method: request.method,
      headers,
      redirect: 'manual',
    });

    return new Response(response.body, {
      status: response.status,
      statusText: response.statusText,
      headers: response.headers,
    });
  },
};
