import type { ApiClient } from "@/api/client";
import { loadOverviewServers, SERVER_PAGE_SIZE, type OrgInventory } from "./inventory";

type Servers = OrgInventory["servers"];

export const POLL_MS = 15_000;

export function canWatch(servers: Servers) {
  return servers.complete && servers.items.length <= SERVER_PAGE_SIZE &&
    servers.items.some((server) => server.status.phase !== "Decommissioned");
}

/**
 * The selected organization shares one list request, never a timer per row.
 * Wait after completion, suspend in the background and stop on errors or a
 * second page. A manual refresh can still read the whole paginated list.
 */
export function watchServers(client: ApiClient, orgId: string, publish: (servers: Servers) => void) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let request: AbortController | undefined;
  let stopped = false;

  function schedule() {
    if (!stopped && !document.hidden && !request && !timer) timer = setTimeout(() => void read(), POLL_MS);
  }

  async function read() {
    timer = undefined;
    if (stopped || document.hidden) return;
    const controller = new AbortController();
    request = controller;
    let result: Servers;
    try {
      result = await loadOverviewServers(client, orgId, controller.signal, 1);
    } catch (error) {
      result = { complete: false, items: [], failure: { error } };
    }
    if (controller.signal.aborted) return;
    request = undefined;
    if (!canWatch(result)) stopped = true;
    publish(result);
    schedule();
  }

  function suspend() {
    clearTimeout(timer);
    timer = undefined;
    request?.abort();
    request = undefined;
  }

  function visibility() {
    if (document.hidden) suspend();
    else schedule();
  }

  document.addEventListener("visibilitychange", visibility);
  schedule();
  return () => {
    stopped = true;
    document.removeEventListener("visibilitychange", visibility);
    suspend();
  };
}
