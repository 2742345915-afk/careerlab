import { useRouter } from 'expo-router';
import { NotificationView } from '../../../../App';
export default function NotificationsRoute() { const router = useRouter(); return <NotificationView onBack={() => router.back()} />; }
