import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeAll, beforeEach, expect, it } from "vitest";
import type { ClientError, ConnectionInput, ProbeSnapshot } from "../../api/dto";
import { keys } from "../../api/query-keys";
import i18n from "../../i18n";
import { cacheEvents, clearAllCaches, readLatestCachedEvents } from "../../storage/event-db";
import { bindRemoteIdentity, readRegistry, saveServer } from "../../storage/registry";
import { sessionPasswords } from "../../storage/session-passwords";
import { ServersPage } from "./ServersPage";
import { supportedApiSchema } from "../../lib/versions";

const OLD_ID = "550e8400-e29b-41d4-a716-446655440000";
const NEW_ID = "38b90b26-86d8-4149-a88f-91a44d36e79f";

function snapshot(serverId: string): ProbeSnapshot {
  return {
    service: {
      service: "nornsd",
      server_id: serverId,
      version: "dev",
      api_schema: supportedApiSchema,
      protocol_versions: { norns: null, agent_config: 1 },
      capacity: { concurrency: 1, using: 0, queuing: 0 },
      capabilities: [],
    },
    health: { status: "ok" },
  };
}

function renderPage(client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) {
  return render(<MemoryRouter><QueryClientProvider client={client}><ServersPage /></QueryClientProvider></MemoryRouter>);
}

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute("open", ""); };
  HTMLDialogElement.prototype.close = function close() { this.removeAttribute("open"); };
});

beforeEach(async () => {
  await i18n.changeLanguage("zh");
  localStorage.clear();
  sessionPasswords.clearAll();
  await clearAllCaches();
});

it("clears local state and rebinds a changed target service", async () => {
  window.__WELL_BRIDGE__ = { invoke: async <T,>(command: string, args?: Record<string, unknown>) => {
    if (command === "normalize_server_url") return String(args?.input) as T;
    if (command === "probe_server") return snapshot(NEW_ID) as T;
    throw new Error(`unexpected command: ${command}`);
  } };
  const saved = await saveServer({ name: "Changed", baseUrl: "http://changed.test", password: "secret", rememberPassword: true });
  bindRemoteIdentity(saved.server.id, OLD_ID);

  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "清除并重新绑定" }));
  const dialog = screen.getByRole("dialog");
  expect(within(dialog).getByRole("heading", { name: "目标服务已改变" })).toBeInTheDocument();
  fireEvent.click(within(dialog).getByRole("button", { name: "清除并重新绑定" }));

  await waitFor(() => expect(readRegistry().servers.find((server) => server.id === saved.server.id)?.remote_server_id).toBe(NEW_ID));
  expect(await screen.findByRole("status")).toHaveTextContent("已清除 Changed 的本地数据并绑定到新目标服务。");
});

it("rebinds a changed target when another record already uses the same root", async () => {
  window.__WELL_BRIDGE__ = { invoke: async <T,>(command: string, args?: Record<string, unknown>) => {
    if (command === "normalize_server_url") return String(args?.input) as T;
    if (command === "probe_server") return snapshot(NEW_ID) as T;
    throw new Error(`unexpected command: ${command}`);
  } };
  const changed = await saveServer({ name: "Changed", baseUrl: "http://changed.test", password: "secret", rememberPassword: true });
  const existing = await saveServer({ name: "Existing", baseUrl: "http://existing.test", password: "secret", rememberPassword: true });
  bindRemoteIdentity(changed.server.id, OLD_ID);
  bindRemoteIdentity(existing.server.id, NEW_ID);
  await cacheEvents(changed.server.id, "subject", [{ seq: "1", type: "test", timestamp: "2026-10-22T00:00:00Z", runtime_id: null, source: "test", payload: null }]);

  renderPage();
  fireEvent.click(await screen.findByRole("button", { name: "清除并重新绑定" }));
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "清除并重新绑定" }));

  await waitFor(() => expect(readRegistry().servers.find((server) => server.id === changed.server.id)?.remote_server_id).toBe(NEW_ID));
  expect(await readLatestCachedEvents(changed.server.id, "subject", 10)).toHaveLength(0);
  expect(await screen.findByRole("status")).toHaveTextContent("已清除 Changed 的本地数据并绑定到新目标服务。");
});

it.each(["http://ecs.test", "http://local.test"])("shows connection status for records sharing a Server Root via %s", async (secondUrl) => {
  window.__WELL_BRIDGE__ = { invoke: async <T,>(command: string, args?: Record<string, unknown>) => {
    if (command === "normalize_server_url") return String(args?.input) as T;
    if (command === "probe_server") return snapshot(OLD_ID) as T;
    throw new Error(`unexpected command: ${command}`);
  } };
  const first = await saveServer({ name: "ECS", baseUrl: "http://ecs.test", password: "secret", rememberPassword: true });
  const second = await saveServer({ name: "Local", baseUrl: secondUrl, password: "secret", rememberPassword: true });
  bindRemoteIdentity(first.server.id, OLD_ID);
  bindRemoteIdentity(second.server.id, OLD_ID);

  renderPage();

  await waitFor(() => expect(screen.getAllByText("在线")).toHaveLength(2));
  expect(screen.getAllByText(`nornsd ${snapshot(OLD_ID).service.version} · API schema ${supportedApiSchema}`)).toHaveLength(2);
  for (const badge of screen.getAllByText("在线")) expect(badge).toHaveClass("status-ok");
  expect(screen.queryByText("重复的 Server Root 记录")).not.toBeInTheDocument();
  for (const button of screen.getAllByRole("button", { name: "进入工作区" })) expect(button).toBeEnabled();
});

it("connects records at the same URL independently using their own tokens and root identities", async () => {
  const probes: ConnectionInput[] = [];
  window.__WELL_BRIDGE__ = { invoke: async <T,>(command: string, args?: Record<string, unknown>) => {
    if (command === "normalize_server_url") return String(args?.input) as T;
    if (command === "probe_server") {
      const connection = args?.connection as ConnectionInput;
      probes.push(connection);
      if (connection.password === "first-token") return snapshot(OLD_ID) as T;
      if (connection.password === "second-token") return snapshot(NEW_ID) as T;
    }
    throw new Error(`unexpected command: ${command}`);
  } };
  const baseUrl = "http://shared.test";
  const first = await saveServer({ name: "First root", baseUrl, password: "first-token", rememberPassword: true });
  const second = await saveServer({ name: "Second root", baseUrl, password: "second-token", rememberPassword: false });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });

  renderPage(client);

  await waitFor(() => {
    const servers = readRegistry().servers;
    expect(servers.find((server) => server.id === first.server.id)?.remote_server_id).toBe(OLD_ID);
    expect(servers.find((server) => server.id === second.server.id)?.remote_server_id).toBe(NEW_ID);
    for (const button of screen.getAllByRole("button", { name: "进入工作区" })) expect(button).toBeEnabled();
  });
  expect(probes).toContainEqual({ base_url: baseUrl, password: "first-token" });
  expect(probes).toContainEqual({ base_url: baseUrl, password: "second-token" });
  for (const [id, remoteId] of [[first.server.id, OLD_ID], [second.server.id, NEW_ID]]) {
    const queries = client.getQueriesData<ProbeSnapshot>({ queryKey: keys.probe(id) });
    expect(queries.some(([, data]) => data?.service.server_id === remoteId)).toBe(true);
    expect(queries.every(([, data]) => !data || data.service.server_id === remoteId)).toBe(true);
  }
});

it("shows incompatible API schemas and blocks workspace access", async () => {
  const message = `incompatible nornsd API schema: server returned ${supportedApiSchema + 1}, Well supports ${supportedApiSchema}`;
  const incompatibleError: ClientError = {
    kind: "protocol",
    httpStatus: null,
    code: null,
    message,
    requestId: null,
    details: {},
  };
  let attempts = 0;
  window.__WELL_BRIDGE__ = { invoke: async <T,>(command: string, args?: Record<string, unknown>) => {
    if (command === "normalize_server_url") return String(args?.input) as T;
    if (command === "probe_server") { attempts += 1; throw incompatibleError; }
    throw new Error(`unexpected command: ${command}`);
  } };
  await saveServer({ name: "Incompatible", baseUrl: "http://incompatible.test", password: "secret", rememberPassword: true });

  renderPage();

  expect(await screen.findByRole("alert")).toHaveTextContent(message);
  expect(screen.getByText("不兼容")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "进入工作区" })).toBeDisabled();
  expect(attempts).toBe(1);
});

it("shows independent connection states for a shared root and hides offline cached capacity", async () => {
  const offlineError: ClientError = {
    kind: "api",
    httpStatus: 503,
    code: null,
    message: "service unavailable",
    requestId: null,
    details: {},
  };
  window.__WELL_BRIDGE__ = { invoke: async <T,>(command: string, args?: Record<string, unknown>) => {
    if (command === "normalize_server_url") return String(args?.input) as T;
    if (command === "probe_server") {
      if ((args?.connection as ConnectionInput).password === "online-token") return snapshot(OLD_ID) as T;
      throw offlineError;
    }
    throw new Error(`unexpected command: ${command}`);
  } };
  const saved = await saveServer({ name: "Offline", baseUrl: "http://offline.test", password: "secret", rememberPassword: true });
  const online = await saveServer({ name: "Online", baseUrl: "http://offline.test", password: "online-token", rememberPassword: true });
  const offline = bindRemoteIdentity(saved.server.id, OLD_ID);
  bindRemoteIdentity(online.server.id, OLD_ID);
  const cached = snapshot(OLD_ID);
  cached.service.capacity = { concurrency: 7, using: 3, queuing: 5 };
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(keys.probe(offline.id, offline.updated_at), cached);

  renderPage(client);

  expect(await screen.findByText("离线")).toBeInTheDocument();
  expect(await screen.findByText("在线")).toHaveClass("status-ok");
  const row = screen.getByRole("heading", { name: "Offline" }).closest("article")!;
  const capacity = row.querySelector(".server-capacity");
  expect(capacity).toHaveTextContent("-");
  expect(capacity).not.toHaveTextContent("3/7");
  expect(capacity).not.toHaveTextContent("5");
});
