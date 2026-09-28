import type { LinkPairInput, LinkPairResult } from '@xallet/link';
import { mobileLinkClient } from '@/services/mobile-link-client';

export type PairMobileLinkHostInput = LinkPairInput;
export type PairMobileLinkHostResult = LinkPairResult;
export const pairMobileLinkHost = (input: PairMobileLinkHostInput) => mobileLinkClient.pair(input);
