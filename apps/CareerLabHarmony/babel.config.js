module.exports = {
  presets: ['module:@react-native/babel-preset'],
  plugins: [({types}) => ({
    name: 'careerlab-harmony-api-base',
    visitor: {
      MemberExpression(member) {
        if (member.matchesPattern('process.env.EXPO_PUBLIC_API_BASE_URL')) {
          member.replaceWith(types.stringLiteral(process.env.EXPO_PUBLIC_API_BASE_URL || 'http://127.0.0.1:3000'));
        }
      },
    },
  })],
};
