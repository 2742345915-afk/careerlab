import { useRouter } from 'expo-router';
import { InterviewList } from '../../../App';
export default function InterviewsRoute() { const router = useRouter(); return <InterviewList onOpen={id => router.push(`/(tabs)/interviews/${id}`)} onCreate={() => router.push('/(tabs)/interviews/new')} />; }
