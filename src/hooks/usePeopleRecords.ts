import useSWR from 'swr';
import { peopleApiClient, type PersonRecord } from '@/services/peopleApiClient';

/** The people list, shared by every caller so one fetch answers "is this member a person yet?". */
export function usePeopleRecords() {
    return useSWR<PersonRecord[]>('people', () => peopleApiClient.list(), { revalidateOnFocus: false, dedupingInterval: 5000 });
}
