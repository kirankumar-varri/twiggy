const MAX_SPEECH_CHARS = 4000;

/**
 * Strips common markdown formatting and noisy symbols so TTS reads assistant
 * replies naturally while preserving plain numbers, punctuation, and ₹ prices.
 */
export function stripMarkdownForSpeech(raw: string): string {
  if (!raw) return '';

  let text = raw
    // Remove fenced code blocks entirely (or keep short labels cleanly).
    .replace(/```[\s\S]*?```/g, ' ')
    // Unwrap inline code backticks.
    .replace(/`([^`]+)`/g, '$1')
    // Convert markdown links [label](url) to just the label.
    .replace(/\[([^\]]+)\]\((?:https?:\/\/|mailto:)[^)]+\)/gi, '$1')
    // Remove bare URLs so voices do not spell out query strings.
    .replace(/https?:\/\/\S+/gi, ' ')
    // Strip simple HTML tags if any leaked through.
    .replace(/<[^>]+>/g, ' ')
    // Remove ATX heading markers (#, ##, ###).
    .replace(/^\s{0,3}#{1,6}\s+/gm, '')
    // Remove blockquote prefixes.
    .replace(/^\s{0,3}>\s?/gm, '')
    // Remove horizontal rules.
    .replace(/^\s*([-*_]){3,}\s*$/gm, ' ')
    // Replace bullet markers (-, *, +, •) with clean sentence spacing.
    .replace(/^\s*[-*+•]\s+/gm, '')
    // Strip emphasis/bold/strikethrough markers while keeping inner text.
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/__([^_]+)__/g, '$1')
    .replace(/~~([^~]+)~~/g, '$1')
    .replace(/(^|\s)\*([^*\n]+)\*(?=\s|[.,!?;:]|$)/g, '$1$2')
    .replace(/(^|\s)_([^_\n]+)_(?=\s|[.,!?;:]|$)/g, '$1$2')
    // Remove any remaining stray markdown symbols (*, #, _, ~, |).
    .replace(/[*#_~|`]+/g, ' ')
    // Collapse newlines and repeated whitespace into crisp spoken pauses.
    .replace(/\n{2,}/g, '. ')
    .replace(/\n/g, ' ')
    .replace(/\s+([.,!?;:])/g, '$1')
    .replace(/([.,!?;:])\s*\./g, '$1')
    .replace(/\s{2,}/g, ' ')
    .trim();

  if (text.length > MAX_SPEECH_CHARS) {
    text = text.slice(0, MAX_SPEECH_CHARS).trimEnd();
  }

  return text;
}
