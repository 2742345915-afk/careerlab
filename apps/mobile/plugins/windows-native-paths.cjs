const { withSettingsGradle, withProjectBuildGradle } = require('expo/config-plugins');

module.exports = function withWindowsNativePaths(config) {
  config = withProjectBuildGradle(config, mod => {
    if (process.platform !== 'win32') return mod;
    const marker = '// CareerLab Windows CMake';
    mod.modResults.contents = mod.modResults.contents.replace(/\n\/\/ CareerLab Windows CMake[\s\S]*?\n}\n(?:\/\/ End CareerLab Windows CMake\n)?/g, '\n');
    if (!mod.modResults.contents.includes(marker)) {
      const settings = `
${marker}
subprojects { subproject ->
  ['com.android.application', 'com.android.library'].each { pluginId ->
    subproject.plugins.withId(pluginId) {
      subproject.android.externalNativeBuild.cmake.version = '3.31.6'
      subproject.android.defaultConfig.externalNativeBuild.cmake.arguments '-DCMAKE_OBJECT_PATH_MAX=180'
    }
  }
}
// End CareerLab Windows CMake
`;
      const anchor = 'apply plugin: "expo-root-project"';
      if (!mod.modResults.contents.includes(anchor)) throw new Error('Expo root Gradle template changed');
      mod.modResults.contents = mod.modResults.contents.replace(anchor, settings + '\n' + anchor);
    }
    return mod;
  });
  return withSettingsGradle(config, mod => {
    if (process.platform !== 'win32') return mod;
    const original = 'ex.autolinkLibrariesFromCommand(expoAutolinking.rnConfigCommand)';
    const replacement = 'ex.autolinkLibrariesFromCommand(["node", new File(rootDir, "../plugins/windows-autolink.cjs").absolutePath, "react-native-config", "--platform", "android", "--json"], rootDir, files(new File(rootDir, "../plugins/windows-autolink.cjs")))';
    if (!mod.modResults.contents.includes(replacement)) {
      if (!mod.modResults.contents.includes(original)) {
        throw new Error('Expo autolinking template changed; Windows native path plugin needs updating.');
      }
      mod.modResults.contents = mod.modResults.contents.replace(original, replacement);
    }
    return mod;
  });
};
