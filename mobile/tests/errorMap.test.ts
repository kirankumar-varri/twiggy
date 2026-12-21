import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { ALL_ERROR_CODES } from '../src/graphql/types.ts';
import { ERROR_MAP, getErrorPresentation } from '../src/errors/errorMap.ts';

describe('errorMap (ADR 0003 D6)', () => {
  it('maps all 20 canonical error codes cleanly', () => {
    assert.equal(ALL_ERROR_CODES.length, 20);
    assert.equal(Object.keys(ERROR_MAP).length, 20);

    for (const code of ALL_ERROR_CODES) {
      const entry = ERROR_MAP[code];
      assert.ok(entry, `Missing mapping for ${code}`);
      assert.equal(entry.code, code);
      assert.ok(entry.title.trim().length > 0, `Empty title for ${code}`);
      assert.ok(entry.message.trim().length > 0, `Empty message for ${code}`);
      assert.ok(entry.recoveryAction.trim().length > 0, `Empty recoveryAction for ${code}`);
      assert.equal(typeof entry.retryable, 'boolean', `Non-boolean retryable for ${code}`);
    }
  });

  it('prefers non-empty server message while preserving recovery action', () => {
    const view = getErrorPresentation('ALLERGEN_CONFLICT', 'Contains peanut oil.');
    assert.equal(view.code, 'ALLERGEN_CONFLICT');
    assert.equal(view.message, 'Contains peanut oil.');
    assert.equal(view.retryable, false);
    assert.equal(view.recoveryRoute, '/profile');
  });

  it('falls back to INTERNAL presentation for unknown codes', () => {
    const view = getErrorPresentation('UNKNOWN_CODE_XYZ');
    assert.equal(view.code, 'INTERNAL');
    assert.equal(view.retryable, true);
  });
});
