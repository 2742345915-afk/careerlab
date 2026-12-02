import { useRouter } from 'expo-router';
import { HistoryView } from '../../../../App';
export default function HistoryRoute() { const router = useRouter(); return <HistoryView onBack={() => router.back()} />; }
