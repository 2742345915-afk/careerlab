import {createContext, useContext} from 'react';

type Navigation = {push: (route: string) => void; replace: (route: string) => void};
const Context = createContext<Navigation | null>(null);
export const NavigationProvider = Context.Provider;
export function useRouter(): Navigation {
  const navigation = useContext(Context);
  if (!navigation) {throw new Error('NavigationProvider is required');}
  return navigation;
}
