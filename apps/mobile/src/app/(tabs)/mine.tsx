import { useRouter } from 'expo-router';
import { api, Mine, client } from '../../../App';
import { useQuery } from '@tanstack/react-query';
export default function MineRoute() { const q = useQuery({queryKey:['me'],queryFn:api.me,retry:false}); const router = useRouter(); if(!q.data)return null; return <Mine user={q.data} onLogout={async()=>{try{await api.logout();}finally{client.clear();router.replace('/login');}}}/>; }
