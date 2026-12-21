/**
 * Untrusted text sanitizer (SEC-06).
 * Restaurant descriptions and external strings are rendered strictly as inert plain text:
 * - Never parsed as HTML or Markdown
 * - Control characters and bidirectional override characters stripped
 * - HTML tags removed and common entities decoded to inert characters only
 * - URLs defanged so UI never auto-links or auto-opens them
 */

const CONTROL_AND_BIDI_RE = /[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F-\u009F\u202A-\u202E\u2066-\u2069\uFEFF]/g;
const SCRIPT_OR_STYLE_BLOCK_RE = /<(script|style)[^>]*>[\s\S]*?<\/\1>/gi;
const HTML_TAG_RE = /<[^>]*>/g;
const URL_SCHEME_RE = /\b(https?|javascript|data|vbscript|file|tel|mailto):(\/\/)?/gi;

function decodeBasicEntities(input: string): string {
  return input
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&quot;/gi, '"')
    .replace(/&#39;/gi, "'")
    .replace(/&amp;/gi, '&');
}

export interface SafeTextResult {
  text: string;
  hadMarkup: boolean;
  hadLinks: boolean;
}

/**
 * Produces strictly inert plain text suitable for React Native <Text> children.
 * Always use plain <Text>{result.text}</Text>; never pass to WebView or Linking.
 */
export function sanitizeUntrustedText(raw: string | null | undefined, maxLength = 500): SafeTextResult {
  if (!raw) {
    return { text: '', hadMarkup: false, hadLinks: false };
  }

  const original = String(raw);
  const withoutControls = original.replace(CONTROL_AND_BIDI_RE, '');
  const withoutBlocks = withoutControls.replace(SCRIPT_OR_STYLE_BLOCK_RE, ' ');
  const hadMarkup = SCRIPT_OR_STYLE_BLOCK_RE.test(withoutControls) || HTML_TAG_RE.test(withoutBlocks);
  SCRIPT_OR_STYLE_BLOCK_RE.lastIndex = 0;
  HTML_TAG_RE.lastIndex = 0;

  let stripped = withoutBlocks.replace(HTML_TAG_RE, ' ');
  stripped = decodeBasicEntities(stripped);
  // Second tag strip prevents double-encoded payloads like &lt;script&gt;.
  stripped = stripped.replace(SCRIPT_OR_STYLE_BLOCK_RE, ' ').replace(HTML_TAG_RE, ' ');

  const hadLinks = URL_SCHEME_RE.test(stripped);
  URL_SCHEME_RE.lastIndex = 0;
  const defanged = stripped.replace(URL_SCHEME_RE, (match) => match.replace(':', '[colon]'));

  const normalized = defanged.replace(/\s+/g, ' ').trim();
  const text = normalized.length > maxLength ? `${normalized.slice(0, maxLength - 3).trimEnd()}...` : normalized;

  return { text, hadMarkup, hadLinks };
}

export function toSafePlainText(raw: string | null | undefined, maxLength = 500): string {
  return sanitizeUntrustedText(raw, maxLength).text;
}
