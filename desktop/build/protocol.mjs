// JSON is valid YAML 1.2. Derive component field names and types from the Go wire contract.
import { readFileSync, writeFileSync } from "node:fs";
const source = readFileSync(
  new URL("../../internal/clientapi/wire/model.go", import.meta.url),
  "utf8",
).replaceAll("\r", "");
const file = new URL("../../api/client/v1/openapi.yaml", import.meta.url);
const schemas = {};
const ref = (name) => ({ $ref: "#/components/schemas/" + name });
function schema(t) {
  if (t.startsWith("*")) return schema(t.slice(1));
  if (t.startsWith("[]"))
    return { type: ["array", "null"], items: schema(t.slice(2)) };
  const type = { int: "integer", string: "string", bool: "boolean" }[t];
  return type ? { type } : ref(t);
}
for (const [, name, body] of source.matchAll(
  /type (\w+) struct \{([^}]+)\}/g,
)) {
  const properties = {};
  for (const [, kind, field] of body.matchAll(
    /(\S+)\s+`json:"(\w+)(?:,omitempty)?"`/g,
  ))
    properties[field] = schema(kind);
  if (!Object.keys(properties).length)
    throw Error("Missing wire model " + name);
  schemas[name] = { type: "object", properties, additionalProperties: false };
}
const content = (name) => ({ "application/json": { schema: ref(name) } });
const paths = {};
function route(method, path, permission, model = "Page") {
  const parameters = [...path.matchAll(/\{(\w+)\}/g)].map(([, name]) => ({
    name,
    in: "path",
    required: true,
    schema: { type: "string" },
  }));
  if (path === "/apps") {
    for (const [name, description] of Object.entries({
      kind: "Platform (Windows, macOS, Linux, Android). Omit for all platforms.",
      category: "Category key returned in options",
      provider: "Full text query, including alternative product names",
      topic: "Exact owner/repository for package details",
      prefer: "UI language for translated category labels",
      page: "One-based page number",
      per_page: "Page size, 1 to 200",
    }))
      parameters.push({
        name,
        in: "query",
        description,
        schema: schemas.Filter.properties[name],
      });
  } else if (method === "get" && model === "Page")
    for (const [name, property] of Object.entries(schemas.Filter.properties))
      parameters.push({ name, in: "query", schema: property });
  if (path === "/searches/{id}/index" || path === "/searches/{id}/results")
    parameters.push({
      name: "presentation",
      in: "query",
      description: "Apply Web title matching to reference links.",
      schema: { type: "string", enum: ["desktop"] },
    });
  if (path === "/resources/{id}")
    parameters.push({
      name: "search_id",
      in: "query",
      schema: { type: "string" },
    });
  const responses = {
    200: { description: "Success", content: content(model) },
    default: { $ref: "#/components/responses/Failure" },
  };
  if (path === "/searches")
    responses[202] = {
      description: "Online task queued",
      content: content("Page"),
    };
  const op = { summary: permission, parameters, responses };
  if (method !== "get")
    op.requestBody = { required: true, content: content("Command") };
  if (path === "/pair") op.security = [];
  if (path === "/capabilities") op.security = [{ device: [] }, {}];
  paths[path] = { ...paths[path], [method]: op };
}
route(
  "get",
  "/capabilities",
  "Protocol negotiation or authenticated session",
  "Session",
);
route("post", "/pair", "Exchange a one-time code in request_id", "Exchange");
route(
  "post",
  "/workspace/read",
  "catalog:read for published views, all management permissions for administrative views",
);
route(
  "post",
  "/workspace/apply",
  "All management permissions. Named forms only, repeated fields preserved.",
);
route(
  "post",
  "/local-access",
  "Private IPC only. Session read-only access and separate DHT and synthetic DNS opt-ins. Never available to remote devices.",
);
route("post", "/searches", "search:execute");
for (const suffix of ["", "/results", "/index"])
  route("get", "/searches/{id}" + suffix, "search:read");
route("post", "/searches/{id}/cancel", "search:execute");
for (const path of ["apps", "catalog", "resources/{id}", "sites", "code"])
  route("get", "/" + path, "catalog:read");
for (const path of ["jobs", "sources", "activity", "origins"])
  route("get", "/" + path, "operations:read");
route("get", "/pending", "resources:manage");
route("get", "/library/categories", "resources:manage");
route("get", "/library/{id}", "resources:manage");
route(
  "post",
  "/library/import",
  "resources:manage, name is title and q contains links",
);
for (const action of ["publish", "edit", "reclassify"])
  route("post", "/library/{id}/" + action, "resources:manage");
for (const action of ["incremental", "backfill", "reset"])
  route("post", "/sources/{id}/" + action, "sources:manage");
route(
  "post",
  "/sources/rss",
  "sources:manage, name and public HTTPS feed in q",
);
route(
  "get",
  "/searches/{id}/facets",
  "search:read, scoped to the current device and result version",
);
route(
  "get",
  "/sources/{id}/settings",
  "sources:manage, editable discovery fields",
);
route(
  "put",
  "/sources/{id}/settings",
  "sources:manage, conditional on revision",
);
route("put", "/sources/{id}", "sources:manage");
route("put", "/collection/state", "collection:manage");
route(
  "put",
  "/collection/network",
  "collection:manage, local IPC only. enabled resumes background requests",
);
route("post", "/jobs/{id}/retry", "jobs:manage, conditional on generation");
route(
  "post",
  "/jobs/{id}/cancel",
  "jobs:manage, conditional on generation and job state",
);
route(
  "post",
  "/jobs/staged/retry",
  "jobs:manage, selected failed staged item ids",
);
route("post", "/links/{id}/check", "jobs:manage");
route("get", "/storage", "backup:create, local IPC only");
route(
  "post",
  "/storage/rehearse",
  "backup:create, verify local manual archive by name",
);
route("post", "/backups", "backup:create");
route("get", "/devices", "devices:manage (server only)");
route(
  "post",
  "/devices/pair",
  "devices:manage (read-only invitation, expires in 5 minutes)",
);
route("post", "/devices/{id}/revoke", "devices:manage");
route("get", "/preferences", "preferences:manage");
route(
  "put",
  "/preferences",
  "preferences:manage, name selects one field, revision required",
);
route("get", "/overview", "catalog:read");
route("get", "/facets/{section}", "catalog:read, for catalog, code or sites");
route("get", "/saved", "saved:manage");
route("get", "/saved/{id}", "saved:manage");
route("post", "/saved/create", "saved:manage");
for (const action of ["edit", "rename", "pause", "resume", "delete", "read"])
  route("post", "/saved/{id}/" + action, "saved:manage");
paths["/downloads/{kind}/{name}"] = {
  get: {
    summary:
      "All management permissions including workspace:manage. Native file save only.",
    parameters: [
      {
        name: "kind",
        in: "path",
        required: true,
        schema: { type: "string", enum: ["backup", "sample"] },
      },
      { name: "name", in: "path", required: true, schema: { type: "string" } },
    ],
    responses: {
      200: {
        description: "Archive or untrusted plain-text sample",
        content: {
          "application/octet-stream": {
            schema: { type: "string", format: "binary" },
          },
        },
      },
      default: { $ref: "#/components/responses/Failure" },
    },
  },
};
const doc = {
  openapi: "3.1.0",
  info: { title: "LinkRadar Desktop", version: "1.0.0" },
  servers: [{ url: "/api/client/v1" }],
  security: [{ device: [] }],
  paths,
  components: {
    securitySchemes: { device: { type: "http", scheme: "bearer" } },
    schemas,
    responses: {
      Failure: {
        description:
          "400, 401, 403, 404, 409, 410, 429 or 503. Honor Retry-After on 429.",
      },
    },
  },
};
const data = JSON.stringify(doc, null, 2) + "\n";
if (process.argv.includes("--check")) {
  if (readFileSync(file, "utf8").replaceAll("\r", "") !== data)
    throw Error("Run node desktop/build/protocol.mjs");
} else writeFileSync(file, data);
