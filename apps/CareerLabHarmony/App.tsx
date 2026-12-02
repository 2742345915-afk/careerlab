import React, {useEffect, useState} from 'react';
import {Alert, BackHandler, Pressable, StyleSheet, Text, View} from 'react-native';
import {QueryClientProvider, useQuery} from '@tanstack/react-query';
import {
  api, client, Busy, Login, Home, Resumes, Jobs, InterviewList,
  InterviewSetup, InterviewRoom, HistoryView, PracticeView, MemoryView,
  NotificationView, Mine, type Tab,
} from '../mobile/App';
import {NavigationProvider} from './src/navigation';
import {clearDrafts} from './src/secure-store';

const tabs: {id: Tab; label: string}[] = [
  {id: 'home', label: '首页'}, {id: 'resumes', label: '资料'},
  {id: 'jobs', label: '岗位'}, {id: 'interviews', label: '练习'},
  {id: 'mine', label: '我的'},
];

function Shell() {
  const [tab, setTab] = useState<Tab>('home');
  const [route, setRoute] = useState('');
  const me = useQuery({queryKey: ['me'], queryFn: api.me, retry: false});
  useEffect(() => {
    const subscription = BackHandler.addEventListener('hardwareBackPress', () => {
      if (!route) {return false;}
      setRoute('');
      return true;
    });
    return () => subscription.remove();
  }, [route]);

  async function logout() {
    try {
      await api.logout();
      clearDrafts();
      client.clear();
      setRoute('');
      setTab('home');
      await me.refetch();
    } catch (error) {
      Alert.alert('退出失败', error instanceof Error ? error.message : '请稍后重试');
    }
  }

  if (me.isPending) {return <Busy />;}
  if (!me.data) {return <Login onSuccess={() => {me.refetch();}} />;}
  const back = () => setRoute('');
  const open = (id: string) => setRoute(`/interviews/${encodeURIComponent(id)}`);
  let page: React.ReactNode;
  if (route === '/interviews/new') {
    page = <InterviewSetup onBack={back} onOpen={open} />;
  } else if (route.startsWith('/interviews/')) {
    page = <InterviewRoom id={decodeURIComponent(route.slice('/interviews/'.length))} onBack={back} />;
  } else if (route.endsWith('/mine/history')) {
    page = <HistoryView onBack={back} />;
  } else if (route.endsWith('/mine/practice')) {
    page = <PracticeView onBack={back} />;
  } else if (route.endsWith('/mine/memory')) {
    page = <MemoryView onBack={back} />;
  } else if (route.endsWith('/mine/notifications')) {
    page = <NotificationView onBack={back} />;
  } else {
    switch (tab) {
      case 'home': page = <Home user={me.data} go={setTab} />; break;
      case 'resumes': page = <Resumes />; break;
      case 'jobs': page = <Jobs />; break;
      case 'interviews': page = <InterviewList onOpen={open} onCreate={() => setRoute('/interviews/new')} />; break;
      case 'mine': page = <Mine user={me.data} onLogout={logout} />; break;
    }
  }
  return (
    <NavigationProvider value={{push: setRoute, replace: setRoute}}>
      <View style={styles.shell}>
        {route.startsWith('/interviews/') && route !== '/interviews/new' &&
          <Text style={styles.notice}>草稿仅在本次使用期间保留，关闭应用前请提交作答。</Text>}
        {!route && tab === 'resumes' &&
          <Text style={styles.notice}>请粘贴资料正文；也可查看已从 Web 上传的资料。</Text>}
        <View style={styles.page}>{page}</View>
        {!route && <View style={styles.tabs}>{tabs.map(item => (
          <Pressable key={item.id} testID={`tab-${item.id}`} accessibilityRole="tab"
            accessibilityState={{selected: tab === item.id}}
            onPress={() => setTab(item.id)} style={styles.tab}>
            <Text style={[styles.label, tab === item.id && styles.selected]}>{item.label}</Text>
          </Pressable>
        ))}</View>}
      </View>
    </NavigationProvider>
  );
}

export default function App() {
  return <QueryClientProvider client={client}><Shell /></QueryClientProvider>;
}

const styles = StyleSheet.create({
  shell: {flex: 1, backgroundColor: '#f4f7f5'},
  page: {flex: 1},
  notice: {paddingHorizontal: 20, paddingVertical: 10, backgroundColor: '#e2f3ee', color: '#0d786f', fontSize: 12},
  tabs: {flexDirection: 'row', backgroundColor: '#fff', borderTopWidth: 1, borderTopColor: '#dce5e1'},
  tab: {flex: 1, minHeight: 56, justifyContent: 'center', alignItems: 'center'},
  label: {color: '#66777c', fontSize: 13},
  selected: {color: '#0d786f', fontWeight: '700'},
});
