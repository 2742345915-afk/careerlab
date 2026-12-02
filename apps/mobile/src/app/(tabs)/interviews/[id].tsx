import { useLocalSearchParams, useRouter } from 'expo-router';
import { InterviewRoom } from '../../../../App';
export default function InterviewRoute() { const { id } = useLocalSearchParams<{id:string}>(); const router = useRouter(); return <InterviewRoom id={id} onBack={() => router.back()} />; }
