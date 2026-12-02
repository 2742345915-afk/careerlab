module.exports = {
  root: true,
  extends: '@react-native',
  overrides: [{files: ['*.cjs'], env: {node: true}, parserOptions: {ecmaVersion: 2022}}],
};
