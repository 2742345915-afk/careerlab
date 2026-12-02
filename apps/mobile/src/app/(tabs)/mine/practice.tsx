import { useRouter } from 'expo-router';
import { PracticeView } from '../../../../App';
export default function PracticeRoute() { const router = useRouter(); return <PracticeView onBack={() => router.back()} />; }
