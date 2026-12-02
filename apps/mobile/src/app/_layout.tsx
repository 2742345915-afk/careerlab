import { Stack, useRouter, useSegments } from 'expo-router';
import { useEffect } from 'react';
import { onlineManager, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { Button, StyleSheet, Text, View } from 'react-native';
import * as Network from 'expo-network';
import { ApiError, request, type User } from '@careerlab/api-client';
import { Busy, client } from '../../App';

export default function RootLayout() {
  return <SafeAreaProvider><QueryClientProvider client={client}><NetworkWatcher/><AuthGate/></QueryClientProvider></SafeAreaProvider>;
}

function NetworkWatcher() {
  useEffect(() => onlineManager.setEventListener(setOnline => {
    // The API can be reachable over a local network without public internet.
    const update = (state: Network.NetworkState) => setOnline(state.isConnected !== false);
    const subscription = Network.addNetworkStateListener(update);
    void Network.getNetworkStateAsync().then(update).catch(() => {});
    return () => subscription.remove();
  }), []);
  return null;
}

async function loadSession() {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 8_000);
  try {
    return (await request<{ user: User }>('/me', { signal: controller.signal })).user;
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return null;
    throw error;
  } finally {
    clearTimeout(timeout);
  }
}

function AuthGate() {
  const router = useRouter(); const segments = useSegments(); const firstSegment = segments[0];
  const me = useQuery({ queryKey: ['me'], queryFn: loadSession, retry: false, networkMode: 'always' });
  useEffect(() => {
    if (me.data === null && firstSegment !== 'login') router.replace('/login');
    if (me.data && firstSegment === 'login') router.replace('/(tabs)');
  }, [firstSegment, me.data, router]);
  if (me.isLoading) return <Busy/>;
  if (me.isError && me.data === undefined) {
    return <View style={styles.connectionError}>
      <Text accessibilityRole="header">暂时无法连接服务</Text>
      <Button title={me.isFetching ? '正在重试…' : '重试'} disabled={me.isFetching} onPress={() => void me.refetch()} />
    </View>;
  }
  return <Stack screenOptions={{ headerShown: false, animation: 'none' }} />;
}

const styles = StyleSheet.create({
  connectionError: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: 12, backgroundColor: '#f4f7f5' },
});
