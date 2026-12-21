import type { CodegenConfig } from '@graphql-codegen/cli';

const config: CodegenConfig = {
  schema: '../graph/schema/schema.graphqls',
  documents: ['src/graphql/operations.ts'],
  generates: {
    './src/graphql/types.ts': {
      plugins: ['typescript', 'typescript-operations'],
      config: {
        useTypeImports: true,
        enumsAsTypes: true,
        scalars: {
          Time: 'string',
        },
        strictScalars: true,
        nonOptionalTypename: true,
      },
    },
  },
};

export default config;
