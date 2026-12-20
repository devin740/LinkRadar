import { api, type Session } from "./bridge";

const key = "linkradar.connection.v1";
type Connection =
  | { local: true; collect: boolean }
  | { local: false; address: string; id: string };
export function remembered(): Connection | undefined {
  try {
    const value = JSON.parse(localStorage.getItem(key) || "null");
    if (value?.local === true && typeof value.collect === "boolean")
      return { local: true, collect: value.collect };
    if (
      value?.local === false &&
      typeof value.address === "string" &&
      typeof value.id === "string" &&
      value.id
    ) {
      const u = new URL(value.address);
      if (
        u.protocol === "https:" &&
        !u.username &&
        !u.password &&
        !u.search &&
        !u.hash
      )
        return { local: false, address: value.address, id: value.id };
    }
  } catch {
    /* Ignore stale or damaged device settings. */
  }
}
export function remember(s: Session, address: string, collect: boolean) {
  const value: Connection = s.local
    ? { local: true, collect }
    : { local: false, address: address.trim(), id: s.instance_id };
  localStorage.setItem(key, JSON.stringify(value));
}
export function restore(c: Connection) {
  return c.local
    ? api.StartLocal(c.collect)
    : api.ConnectServer(c.address, c.id, "");
}
