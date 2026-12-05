import type { Response } from 'k6/http';

// k6 distinguishes HTTP request timeouts from TCP connection timeouts.
const HTTP_REQUEST_TIMEOUT = 1050;
const TCP_DIAL_TIMEOUT = 1211;

export function isJSON(response: Response): boolean {
  const contentType = response.headers['Content-Type'] || response.headers['content-type'] || '';
  return /^application\/json(?:\s*;|$)/i.test(contentType);
}

// Invalid JSON is a failed response contract, not an exception escaping an iteration.
export function responseJSON(response: Response): unknown {
  try { return response.json(); }
  catch (_) { return undefined; }
}

export function isTimeout(response: Response): boolean {
  return response.error_code === HTTP_REQUEST_TIMEOUT || response.error_code === TCP_DIAL_TIMEOUT;
}
