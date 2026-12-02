import { useRouter } from 'expo-router';
import { Login } from '../../App';
export default function LoginRoute() { const router = useRouter(); return <Login onSuccess={()=>router.replace('/(tabs)')}/>; }
