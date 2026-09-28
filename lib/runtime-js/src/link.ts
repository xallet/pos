/** Provider-neutral protocol and capabilities shared by Link Packages. */
export const XalletLinkCommandProtocolVersion = 'xallet.link.v1' as const;

export type XalletLinkCommand = {
  id: string;
  loadId: string;
  contextId: string;
  capability: string;
  payload: Record<string, unknown>;
  expiresAt: string;
};

export function xalletLinkCommandPollSigningPayload(nodeId: string, contextId: string, occurredAt: string): string {
  return [XalletLinkCommandProtocolVersion + ':poll', nodeId, contextId, occurredAt].join('\n');
}

export function xalletLinkCommandResultSigningPayload(
  nodeId: string,
  contextId: string,
  commandId: string,
  success: boolean,
  resultDigest: string,
  occurredAt: string,
): string {
  return [XalletLinkCommandProtocolVersion + ':result', nodeId, contextId, commandId, String(success), resultDigest, occurredAt].join('\n');
}

/** Capabilities advertised by the native mobile Link Package. */
export const XalletMobileLinkCapabilities = [
  'link.lifecycle',
  'link.identity',
  'link.pairing',
  'link.sync',
  'mobile.shareSheet',
  'approval.prompt',
] as const;
