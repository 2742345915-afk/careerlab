import { useRouter } from 'expo-router';
import { useQuery } from '@tanstack/react-query';
import { api, Home } from '../../../App';

export default function HomeRoute() {
  const router = useRouter(); const q = useQuery({ queryKey: ['me'], queryFn: api.me, retry: false });
  if (q.isLoading || !q.data) return null;
  return <Home user={q.data} go={tab => router.push(tab === 'home' ? '/(tabs)' : `/(tabs)/${tab}` as never)} />;
}
