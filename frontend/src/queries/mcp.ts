import { defineQueryOptions } from "@pinia/colada";

import * as mcp from "@services/mcp/service";

export const MCP_QUERY_KEYS = {
  root: ["mcp"] as const,
  toolPrompts: () => [...MCP_QUERY_KEYS.root, "tool-prompts"] as const,
  tools: () => [...MCP_QUERY_KEYS.root, "tools"] as const,
  access: () => [...MCP_QUERY_KEYS.root, "access"] as const,
};

export const toolPromptsQuery = defineQueryOptions({
  key: MCP_QUERY_KEYS.toolPrompts(),
  query: async () => (await mcp.ListToolPrompts()) ?? [],
});

export const toolsQuery = defineQueryOptions({
  key: MCP_QUERY_KEYS.tools(),
  query: async () => (await mcp.ListTools()) ?? [],
});

/** Reads the address of the server of PMT's tools, and its access token. */
export const accessQuery = defineQueryOptions({
  key: MCP_QUERY_KEYS.access(),
  query: () => mcp.ResolveAccess(),
});
