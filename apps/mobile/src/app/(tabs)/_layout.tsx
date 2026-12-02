import { Tabs } from 'expo-router';
import { Text } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';
import { C } from '../../mobile-theme';

export default function TabLayout() {
  return <SafeAreaView edges={['top', 'left', 'right']} style={{flex: 1, backgroundColor: C.paper}}>
    <Tabs screenOptions={{ headerShown: false, animation: 'none', lazy: true, tabBarActiveTintColor: C.teal, tabBarInactiveTintColor: C.muted, tabBarStyle: { borderTopColor: C.line, backgroundColor: C.white } }}>
    <Tabs.Screen name="index" options={{ title: '首页', tabBarIcon: ({color}) => <Text style={{color,fontSize:18}}>⌂</Text> }} />
    <Tabs.Screen name="resumes" options={{ title: '资料', tabBarIcon: ({color}) => <Text style={{color,fontSize:18}}>▤</Text> }} />
    <Tabs.Screen name="jobs" options={{ title: '岗位', tabBarIcon: ({color}) => <Text style={{color,fontSize:18}}>◎</Text> }} />
    <Tabs.Screen name="interviews" options={{ title: '面试', tabBarIcon: ({color}) => <Text style={{color,fontSize:18}}>◷</Text> }} />
    <Tabs.Screen name="mine" options={{ title: '我的', tabBarIcon: ({color}) => <Text style={{color,fontSize:18}}>○</Text> }} />
    </Tabs>
  </SafeAreaView>;
}
