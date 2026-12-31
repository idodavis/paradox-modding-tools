import { defineQueryOptions } from "@pinia/colada";

import { UNWATCHED_STALE_TIME } from "@/lib/query";
import * as agent from "@services/agent/service";

export const AGENT_QUERY_KEYS = {
  root: ["agent"] as const,
  agents: () => [...AGENT_QUERY_KEYS.root, "agents"] as const,
  files: () => [...AGENT_QUERY_KEYS.root, "files"] as const,
  node: () => [...AGENT_QUERY_KEYS.root, "node"] as const,
};

/** Lists the agents, with the versions their registry on the network offers. */
export const agentsQuery = defineQueryOptions({
  key: AGENT_QUERY_KEYS.agents(),
  query: async () => (await agent.ListAgents()) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
});

/** Lists the files the agents follow, some of them in the user's home folder. */
export const agentFilesQuery = defineQueryOptions({
  key: AGENT_QUERY_KEYS.files(),
  query: async () => (await agent.ListAgentFiles()) ?? [],
  staleTime: UNWATCHED_STALE_TIME,
});

export const nodeQuery = defineQueryOptions({
  key: AGENT_QUERY_KEYS.node(),
  query: () => agent.DescribeNode(),
  staleTime: UNWATCHED_STALE_TIME,
});
