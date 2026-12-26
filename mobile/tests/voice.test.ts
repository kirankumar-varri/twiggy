import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { stripMarkdownForSpeech } from '../src/domain/speechText.ts';

const mobileRoot = fileURLToPath(new URL('..', import.meta.url));

describe('Voice output markdown cleanup (stripMarkdownForSpeech)', () => {
  it('strips bold, italic, headings, bullets, links, URLs, and code blocks while preserving prices', () => {
    const input = [
      '## Recommended Dinner',
      '- **Masala Dosa** — ₹180 (veg, *verified*)',
      '- [View Menu](https://twiggy-genie.expo.app/restaurant/1)',
      'Visit https://example.com/details for more.',
      '```json',
      '{"secret": true}',
      '```',
      'Use `add_to_cart` to add __Idli Sambar__.',
    ].join('\n');

    const cleaned = stripMarkdownForSpeech(input);
    assert.doesNotMatch(cleaned, /[#*`~_]/);
    assert.doesNotMatch(cleaned, /https?:\/\//);
    assert.doesNotMatch(cleaned, /secret/);
    assert.match(cleaned, /Recommended Dinner/);
    assert.match(cleaned, /Masala Dosa/);
    assert.match(cleaned, /₹180/);
    assert.match(cleaned, /View Menu/);
    assert.match(cleaned, /Idli Sambar/);
  });

  it('handles empty text and caps very long replies', () => {
    assert.equal(stripMarkdownForSpeech(''), '');
    assert.equal(stripMarkdownForSpeech('   ***  ###  '), '');
    const longText = 'biryani '.repeat(1000);
    assert.ok(stripMarkdownForSpeech(longText).length <= 4000);
  });
});

describe('Voice input/output integration invariants', () => {
  it('wires useSpeech stop-on-blur, auto-read toggle, and accessible bubble buttons in chat.tsx', () => {
    const chatSrc = readFileSync(join(mobileRoot, 'app', '(tabs)', 'chat.tsx'), 'utf8');
    assert.match(chatSrc, /useSpeech\(/);
    assert.match(chatSrc, /useFocusEffect[\s\S]{0,120}stopSpeech\(\)/);
    assert.match(chatSrc, /Disable auto-read replies/);
    assert.match(chatSrc, /Enable auto-read replies/);
    assert.match(chatSrc, /Stop reading message aloud/);
    assert.match(chatSrc, /Read message aloud/);
  });

  it('keeps useVoiceInput isolated inside ChatComposer with graceful fallback and accessible labels', () => {
    const chatSrc = readFileSync(join(mobileRoot, 'app', '(tabs)', 'chat.tsx'), 'utf8');
    const composerIdx = chatSrc.indexOf('const ChatComposer = memo(');
    const voiceIdx = chatSrc.indexOf('useVoiceInput({');
    assert.ok(composerIdx > -1, 'ChatComposer must stay memoized');
    assert.ok(voiceIdx > composerIdx, 'useVoiceInput must live inside ChatComposer so listening never re-renders the message list');
    assert.match(chatSrc, /Start voice input/);
    assert.match(chatSrc, /Stop voice input/);
    assert.match(chatSrc, /Voice input unavailable in this browser/);
    assert.match(chatSrc, /twiggyMicPulse/);

    const speechHook = readFileSync(join(mobileRoot, 'src', 'hooks', 'useSpeech.ts'), 'utf8');
    assert.match(speechHook, /expo-speech/);
    assert.match(speechHook, /stripMarkdownForSpeech/);
    assert.match(speechHook, /Speech\.stop\(\)/);

    const voiceHook = readFileSync(join(mobileRoot, 'src', 'hooks', 'useVoiceInput.ts'), 'utf8');
    assert.match(voiceHook, /webkitSpeechRecognition/);
    assert.match(voiceHook, /interimResults\s*=\s*true/);
    assert.match(voiceHook, /en-IN/);
  });
});
