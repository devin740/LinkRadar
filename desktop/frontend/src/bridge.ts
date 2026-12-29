import { Flags, System } from "@wailsio/runtime";

// Use the desktop host even when the selected library is on a remote server.
export function clientHardware() {
  let arch = "";
  try {
    arch = Flags.GetFlag("hostArch");
  } catch {
    // A development preview may have no Wails flags.
  }
  return {
    os:
      System.IsMac() || /Mac/i.test(navigator.platform)
        ? "macOS"
        : System.IsWindows() || /Win/i.test(navigator.platform)
          ? "Windows"
          : "Linux",
    arch:
      arch || (System.IsARM64() ? "arm64" : System.IsAMD64() ? "amd64" : ""),
  };
}

export * as api from "../bindings/github.com/devin740/LinkRadar/desktop/internal/bridge/service";
export type {
  StoreApp,
  Installer,
  Activity,
  LiveJob,
  Hour,
  Job,
  Facet,
  Inventory,
  Item,
  Page,
  Session,
  Filter,
  Command,
  Control,
  Field,
} from "../bindings/github.com/devin740/LinkRadar/internal/clientapi/wire/models";
