import { useRouter } from 'expo-router';
import { InterviewSetup } from '../../../../App';
export default function NewInterviewRoute() { const router = useRouter(); return <InterviewSetup onBack={() => router.back()} onOpen={id => router.replace(`/(tabs)/interviews/${id}`)} />; }
