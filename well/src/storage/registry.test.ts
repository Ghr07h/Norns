import { bindRemoteIdentity, disconnectServer, passwordFor, readRegistry, saveServer } from "./registry";
import { sessionPasswords } from "./session-passwords";
import { REGISTRY_KEY } from "./registry-schema";

beforeEach(() => {
  localStorage.clear();
  sessionPasswords.clearAll();
  window.__WELL_BRIDGE__ = { invoke: async <T,>(_command: string, args?: Record<string, unknown>) => {
    const input = String(args?.input).trim().replace(/\/$/, "").toLowerCase();
    return input as T;
  } };
});

it("keeps stable local identity and clears remote identity when URL changes", async () => {
  const first = await saveServer({ name: "Local", baseUrl: "HTTP://LOCALHOST:28081/", password: "secret", rememberPassword: true });
  bindRemoteIdentity(first.server.id, "550e8400-e29b-41d4-a716-446655440000");
  const changed = await saveServer({ id: first.server.id, name: "Local", baseUrl: "http://localhost:28082", password: "session", rememberPassword: false });
  expect(changed.server.id).toBe(first.server.id);
  expect(changed.server.remote_server_id).toBeUndefined();
  expect(changed.server.last_connected_at).toBeNull();
  expect(passwordFor(changed.server)).toBe("session");
  expect(readRegistry().servers).toHaveLength(1);
});

it("allows the same URL under different names with independent identities and tokens", async () => {
  const first = await saveServer({ name: "One", baseUrl: "http://one.test", password: "x", rememberPassword: true });
  const second = await saveServer({ name: "Two", baseUrl: "HTTP://ONE.TEST/", password: "y", rememberPassword: false });
  expect(first.server.base_url).toBe(second.server.base_url);
  expect(first.server.id).not.toBe(second.server.id);
  expect(passwordFor(first.server)).toBe("x");
  expect(passwordFor(second.server)).toBe("y");
  const remoteId = "550e8400-e29b-41d4-a716-446655440000";
  bindRemoteIdentity(first.server.id, remoteId);
  bindRemoteIdentity(second.server.id, remoteId);
  expect(readRegistry().servers.map((server) => server.remote_server_id)).toEqual([remoteId, remoteId]);
  disconnectServer(second.server.id);
  expect(passwordFor(second.server)).toBeUndefined();
  expect(passwordFor(first.server)).toBe("x");
});

it("rejects only matching trimmed names and canonical URLs when adding a server", async () => {
  const input = { name: "One", baseUrl: "http://one.test", password: "x", rememberPassword: true };
  await saveServer(input);
  await expect(saveServer({ ...input, name: " One ", baseUrl: "HTTP://ONE.TEST/", password: "other" })).rejects.toThrow("duplicate_server_name_url");
  expect(readRegistry().servers).toHaveLength(1);
  await saveServer({ ...input, baseUrl: "http://two.test" });
  expect(readRegistry().servers).toHaveLength(2);
});

it("checks name and URL conflicts when editing while excluding the current record", async () => {
  const input = { name: "One", baseUrl: "http://one.test", password: "x", rememberPassword: true };
  const first = await saveServer(input);
  const second = await saveServer({ ...input, name: "Two" });
  const unchanged = await saveServer({ ...input, id: first.server.id });
  expect(unchanged.server.id).toBe(first.server.id);
  const before = readRegistry().servers;
  await expect(saveServer({ ...input, id: second.server.id })).rejects.toThrow("duplicate_server_name_url");
  expect(readRegistry().servers).toEqual(before);
  const moved = await saveServer({ ...input, id: second.server.id, baseUrl: "http://two.test" });
  expect(moved.urlChanged).toBe(true);
  await expect(saveServer({ ...input, id: second.server.id })).rejects.toThrow("duplicate_server_name_url");
  const renamed = await saveServer({ ...input, id: first.server.id, name: "Renamed" });
  expect(renamed.urlChanged).toBe(false);
});

it("keeps valid records when another stored record is corrupt", async () => {
  const valid = await saveServer({ name: "Valid", baseUrl: "http://valid.test", password: "x", rememberPassword: true });
  localStorage.setItem(REGISTRY_KEY, JSON.stringify({ version: 1, servers: [valid.server, { id: 42 }] }));
  const snapshot = readRegistry();
  expect(snapshot.servers).toEqual([valid.server]);
  expect(snapshot.errors).toEqual(["corrupt_server_records"]);
});

it("stores an unremembered password only for the session and disconnects it", async () => {
  const saved = await saveServer({ name: "Session", baseUrl: "http://session.test", password: "temporary", rememberPassword: false });
  expect(saved.server.password).toBeUndefined();
  expect(passwordFor(saved.server)).toBe("temporary");
  disconnectServer(saved.server.id);
  expect(passwordFor(saved.server)).toBeUndefined();
});
