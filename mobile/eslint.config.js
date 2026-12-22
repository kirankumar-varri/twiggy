/**
 * ESLint 9 flat config for Twiggy Genie Mobile.
 *
 * Currently covers JavaScript configuration files because @typescript-eslint/parser
 * and eslint-config-expo are not yet installed in node_modules.
 * TypeScript and TSX files are validated with `npm run typecheck` (`tsc --noEmit`).
 */
module.exports = [
  {
    ignores: [
      'node_modules/**',
      '.expo/**',
      '.expo-verify-dist/**',
      'dist/**',
      '**/*.ts',
      '**/*.tsx',
    ],
  },
  {
    files: ['**/*.js', '**/*.cjs', '**/*.mjs'],
    languageOptions: {
      ecmaVersion: 2022,
      sourceType: 'commonjs',
      globals: {
        module: 'readonly',
        exports: 'readonly',
        require: 'readonly',
        __dirname: 'readonly',
        __filename: 'readonly',
        process: 'readonly',
        console: 'readonly',
      },
    },
    rules: {
      'no-unused-vars': ['error', { argsIgnorePattern: '^_' }],
      'no-undef': 'error',
      'no-console': 'warn',
      eqeqeq: ['error', 'always'],
      'prefer-const': 'error',
    },
  },
];
