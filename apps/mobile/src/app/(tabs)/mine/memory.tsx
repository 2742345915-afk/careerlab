import { useRouter } from 'expo-router';
import { MemoryView } from '../../../../App';
export default function MemoryRoute() { const router = useRouter(); return <MemoryView onBack={() => router.back()} />; }
