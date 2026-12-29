// Inventory only. This catches newly unmapped Web entry points and dangling
// mappings, but cannot establish behavioural equivalence or test permissions.
import { readFileSync } from "node:fs";
const read = (name) =>
  readFileSync(
    new URL("../../internal/web/" + name + ".go", import.meta.url),
    "utf8",
  );
const registered = (source) =>
  [...source.matchAll(/mux\.Handle(?:Func)?\("([^"]+)"/g)].map((m) => m[1]);
const inventory = new Set([
  ...registered(read("server")),
  ...registered(read("admin")),
]);
const mappings = new Map();
function map(group, routes) {
  for (const key of routes) {
    if (!inventory.has(key) || mappings.has(key))
      throw Error("Missing or duplicated Web route " + key);
    mappings.set(key, group);
  }
}
const workbench = read("workbench");
for (const [method, group] of [
  ["GET", "views"],
  ["POST", "writes"],
]) {
  const start = workbench.indexOf(group + " := map[string]http.HandlerFunc{");
  const section = workbench.slice(
    start,
    workbench.indexOf("for p, h := range " + group, start),
  );
  map(
    "工作台",
    [...section.matchAll(/"(\/[^"]+)"(?:\]|:)/g)].map(
      (m) => method + " " + m[1],
    ),
  );
}
map(
  "本机可选只读服务",
  registered(read("local_access")).map((key) =>
    key === "POST /mcp" ? "/mcp" : key,
  ),
);
map("桌面原生入口", [
  "GET /{$}",
  "GET /apps",
  "GET /apps/{owner}/{repo}",
  "GET /lang",
  "POST /preferences",
  "GET /settings",
  "GET /search",
  "POST /search",
  "POST /api/search/online",
  "GET /api/search/tasks/{id}",
  "GET /api/activity",
  "GET /admin/api/overview",
  "GET /admin/backups/{name}",
  "GET /admin/samples/{id}",
]);
map("Web 表单与局部刷新", [
  "POST /r/{id}/feedback",
  "POST /personal/titles",
  "GET /admin/seed-progress",
  "GET /admin/collect/reasons",
]);
map("Web 私人订阅（桌面已移除）", ["GET /admin/saved","POST /admin/saved"]);
map("Web 身份与会话", [
  "GET /admin/guide",
  "GET /setup",
  "POST /setup",
  "GET /admin/login",
  "POST /admin/login",
  "POST /admin/logout",
  "GET /admin/password",
  "POST /admin/password",
]);
map("服务端专用", [
  "POST /internal/v1/ingest",
]);
map("站点与部署", [
  "GET /static/",
  "GET /sitemap.xml",
  "GET /robots.txt",
  "GET /healthz",
  "GET /readyz",
  "/api/client/v1/",
  "/",
]);
for (const key of inventory)
  if (!mappings.has(key)) throw Error("Unmapped Web route " + key);
const groups = new Set(mappings.values());
console.log("Web 注册项", inventory.size);
for (const group of groups) {
  const list = [...mappings].filter(([, g]) => g === group).map(([key]) => key);
  console.log("\n" + group + " (" + list.length + ")");
  console.log(list.sort().join("\n"));
}
