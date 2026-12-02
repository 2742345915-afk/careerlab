import {useQuery} from '@tanstack/react-query';
import {userModelConfigQuery} from '@careerlab/api-client';

export default function useModelConfig(){
    const query=useQuery(userModelConfigQuery);
    return {...query,ready:query.isSuccess&&query.data.configured};
}
