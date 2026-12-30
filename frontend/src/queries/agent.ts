import { defineQueryOptions } from "@pinia/colada";

import * as agent from "@services/agent/service";

export const AGENT_QUERY_KEYS = {
  root: ["agent"] as const,
  agents: () => [...AGENT_QUERY_KEYS.root, "agents"] as const,
  files: () => [...AGENT_QUERY_KEYS.root, "files"] as const,
  node: () => [...AGENT_QUERY_KEYS.root, "node"] as const,
};

export const agentsQuery = defineQueryOptions({
  key: AGENT_QUERY_KEYS.agents(),
  query: async () => (await agent.ListAgents()) ?? [],
});

export const agentFilesQuery = defineQueryOptions({
  key: AGENT_QUERY_KEYS.files(),
  query: async () => (await agent.ListAgentFiles()) ?? [],
});

export const nodeQuery = defineQueryOptions({
  key: AGENT_QUERY_KEYS.node(),
  query: () => agent.DescribeNode(),
});
