import React from 'react';
import Renderer, {act} from 'react-test-renderer';
import {Alert} from 'react-native';
import App from '../App';
import {api, client} from '../../mobile/App';
import {getItemAsync, setItemAsync} from '../src/secure-store';

jest.mock('../../mobile/App', () => {
  const MockReact = require('react');
  const {Text, Pressable} = require('react-native');
  const {QueryClient} = require('@tanstack/react-query');
  const button = (label: string, onPress: () => void) => MockReact.createElement(Pressable, {testID: label, onPress}, MockReact.createElement(Text, null, label));
  return {
    client: new QueryClient({defaultOptions: {queries: {retry: false, gcTime: 0}}}),
    api: {me: jest.fn(), logout: jest.fn()},
    Busy: () => MockReact.createElement(Text, null, 'busy'),
    Login: ({onSuccess}: {onSuccess: () => void}) => button('login', onSuccess),
    Home: () => MockReact.createElement(Text, null, 'home'),
    Resumes: () => MockReact.createElement(Text, null, 'resumes'),
    Jobs: () => MockReact.createElement(Text, null, 'jobs'),
    InterviewList: ({onCreate}: {onCreate: () => void}) => button('create', onCreate),
    InterviewSetup: ({onOpen}: {onOpen: (id: string) => void}) => button('start', () => onOpen('id/with spaces')),
    InterviewRoom: ({id, onBack}: {id: string; onBack: () => void}) => button(id, onBack),
    HistoryView: ({onBack}: {onBack: () => void}) => button('history-back', onBack),
    Mine: ({onLogout}: {onLogout: () => void}) => {
      const router = require('../src/navigation').useRouter();
      return MockReact.createElement(MockReact.Fragment, null,
        button('history', () => router.push('/(tabs)/mine/history')),
        button('logout', onLogout));
    },
  };
});

async function settle() {
  await act(async () => {await new Promise(resolve => setTimeout(resolve, 20));});
}

afterEach(() => {client.clear(); jest.clearAllMocks();});

test('authenticates, opens an encoded interview route, returns and clears private drafts on logout', async () => {
  const me = api.me as jest.Mock;
  me.mockRejectedValue(new Error('unauthorized'));
  let tree!: Renderer.ReactTestRenderer;
  await act(async () => {tree = Renderer.create(<App />);});
  await settle();
  me.mockResolvedValue({id: 'u', name: 'Tester', email: 'test@example.com'});
  await act(async () => {tree.root.findByProps({testID: 'login'}).props.onPress();});
  await settle();
  const selectTab = async (id: string) => {
    await act(async () => {tree.root.findByProps({testID: `tab-${id}`}).props.onPress();});
  };
  await selectTab('interviews');
  await act(async () => {tree.root.findByProps({testID: 'create'}).props.onPress();});
  await act(async () => {tree.root.findByProps({testID: 'start'}).props.onPress();});
  expect(tree.root.findByProps({testID: 'id/with spaces'})).toBeDefined();
  expect(tree.root.findAllByProps({accessibilityRole: 'tab'})).toHaveLength(0);
  await act(async () => {tree.root.findByProps({testID: 'id/with spaces'}).props.onPress();});
  await selectTab('mine');
  await act(async () => {tree.root.findByProps({testID: 'history'}).props.onPress();});
  await act(async () => {tree.root.findByProps({testID: 'history-back'}).props.onPress();});
  await setItemAsync('private-draft', 'answer');
  const alert = jest.spyOn(Alert, 'alert').mockImplementation(() => {});
  (api.logout as jest.Mock).mockRejectedValueOnce(new Error('offline'));
  await act(async () => {await tree.root.findByProps({testID: 'logout'}).props.onPress();});
  expect(await getItemAsync('private-draft')).toBe('answer');
  expect(alert).toHaveBeenCalledWith('退出失败', 'offline');
  (api.logout as jest.Mock).mockResolvedValue(undefined);
  me.mockRejectedValue(new Error('unauthorized'));
  await act(async () => {await tree.root.findByProps({testID: 'logout'}).props.onPress();});
  await settle();
  expect(api.logout).toHaveBeenCalledTimes(2);
  expect(await getItemAsync('private-draft')).toBeNull();
  expect(tree.root.findByProps({testID: 'login'})).toBeDefined();
  await act(async () => {tree.unmount();});
  alert.mockRestore();
});
