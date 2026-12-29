import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Download, ExternalLink, Search, X, LoaderCircle } from "lucide-react";
import {
  siBlender,
  siFirefox,
  siObsstudio,
  siKrita,
  siGimp,
  siInkscape,
  siAudacity,
  siKdenlive,
  siLibreoffice,
  siZotero,
  siThunderbird,
  siKeepassxc,
  siSharex,
  siSyncthing,
  siGodotengine,
  siRustdesk,
  siNotepadplusplus,
  siJoplin,
  siFreecad,
  siNeovim,
  siVscodium,
} from "simple-icons";
import { api, clientHardware } from "./bridge";
import { architecture } from "./installers";
import type { Translate } from "./i18n";
type App = [string, typeof siBlender, string, string, string, string?, string?];
// Icons are bundled. Browsing and filtering the catalogue require no network.
const apps: App[] = [
  [
    "Firefox",
    siFirefox,
    "网络",
    "开源网页浏览器",
    "https://www.mozilla.org/firefox/new/",
  ],
  [
    "LibreOffice",
    siLibreoffice,
    "办公",
    "文档、电子表格与演示文稿",
    "https://www.libreoffice.org/download/download-libreoffice/",
  ],
  [
    "RustDesk",
    siRustdesk,
    "网络",
    "跨平台远程桌面",
    "https://rustdesk.com/",
    "rustdesk",
  ],
  [
    "VSCodium",
    siVscodium,
    "开发",
    "开源代码编辑器",
    "https://vscodium.com/",
    "vscodium",
  ],
  [
    "OBS Studio",
    siObsstudio,
    "影音",
    "屏幕录制和直播推流",
    "https://obsproject.com/download",
  ],
  [
    "Blender",
    siBlender,
    "设计",
    "三维建模与动画制作",
    "https://www.blender.org/download/",
  ],
  [
    "KeePassXC",
    siKeepassxc,
    "工具",
    "本地密码管理器",
    "https://keepassxc.org/download/",
    "keepassxc",
  ],
  [
    "ShareX",
    siSharex,
    "工具",
    "截图与屏幕录制",
    "https://getsharex.com/downloads",
    "sharex",
    "Windows",
  ],
  [
    "Joplin",
    siJoplin,
    "办公",
    "笔记与待办事项",
    "https://joplinapp.org/help/install/",
    "joplin",
  ],
  [
    "Syncthing",
    siSyncthing,
    "网络",
    "多设备文件同步",
    "https://syncthing.net/downloads/",
    "syncthing",
  ],
  [
    "Krita",
    siKrita,
    "设计",
    "数字绘画与插画",
    "https://krita.org/en/download/",
  ],
  [
    "Godot Engine",
    siGodotengine,
    "开发",
    "2D 与 3D 游戏引擎",
    "https://godotengine.org/download/",
    "godot",
  ],
  [
    "FreeCAD",
    siFreecad,
    "设计",
    "参数化三维设计",
    "https://www.freecad.org/downloads.php",
    "freecad",
  ],
  [
    "Notepad++",
    siNotepadplusplus,
    "开发",
    "文本与源代码编辑器",
    "https://notepad-plus-plus.org/downloads/",
    "notepad",
    "Windows",
  ],
  [
    "Zotero",
    siZotero,
    "办公",
    "文献管理与引用",
    "https://www.zotero.org/download/",
  ],
  [
    "Neovim",
    siNeovim,
    "开发",
    "可扩展的终端编辑器",
    "https://neovim.io/",
    "neovim",
  ],
  [
    "Thunderbird",
    siThunderbird,
    "办公",
    "邮件、日历与联系人",
    "https://www.thunderbird.net/",
  ],
  [
    "Kdenlive",
    siKdenlive,
    "影音",
    "多轨视频剪辑",
    "https://kdenlive.org/download/",
  ],
  [
    "GIMP",
    siGimp,
    "设计",
    "图像编辑与照片处理",
    "https://www.gimp.org/downloads/",
  ],
  [
    "Inkscape",
    siInkscape,
    "设计",
    "矢量图形设计",
    "https://inkscape.org/release/",
  ],
  [
    "Audacity",
    siAudacity,
    "影音",
    "音频录制与编辑",
    "https://www.audacityteam.org/download/",
  ],
];
export const appCount = apps.length;
const tags: Record<string, string[]> = {
  Firefox: ["浏览器", "隐私保护"],
  LibreOffice: ["办公套件", "文档"],
  RustDesk: ["远程桌面", "自托管"],
  VSCodium: ["编辑器", "编程"],
  "OBS Studio": ["直播", "录屏"],
  Blender: ["3D", "动画"],
  KeePassXC: ["密码管理", "隐私保护"],
  ShareX: ["截图", "录屏"],
  Joplin: ["笔记", "Markdown"],
  Syncthing: ["同步", "自托管"],
  Krita: ["绘画", "图像编辑"],
  "Godot Engine": ["游戏开发", "3D"],
  FreeCAD: ["CAD", "3D"],
  "Notepad++": ["编辑器", "文本"],
  Zotero: ["文献", "论文"],
  Neovim: ["编辑器", "终端"],
  Thunderbird: ["邮件", "日历"],
  Kdenlive: ["视频剪辑", "多轨"],
  GIMP: ["图像编辑", "照片"],
  Inkscape: ["矢量图", "SVG"],
  Audacity: ["音频编辑", "录音"],
};
const systems = ["Windows", "macOS", "Linux"];
function system(file: string) {
  if (/\.(exe|msix?|msi)$/i.test(file)) return "Windows";
  if (/\.(dmg|pkg)$/i.test(file)) return "macOS";
  if (/\.(deb|rpm|appimage|flatpak)$/i.test(file)) return "Linux";
  if (/darwin|macos|osx|mac\b/i.test(file)) return "macOS";
  if (/windows|win(32|64|-|_)|mingw/i.test(file)) return "Windows";
  if (/linux|ubuntu/i.test(file)) return "Linux";
  return "";
}
export function Software({
  quickSearch,
  t,
  open,
  keyword: q,
  input: type,
}: {
  quickSearch?: React.ReactNode;
  t: Translate;
  open: (url: string) => void;
  keyword: string;
  input: (q: string) => void;
}) {
  const [group, pick] = useState(""),
    [tag, setTag] = useState(""),
    [os, filter] = useState(""),
    [detail, view] = useState<App>(),
    [selection, choose] = useState<App>(),
    [file, refine] = useState("");
  const list = apps.filter(
    ([name, , category, desc, , , only]) =>
      (!group || category === group) &&
      (!tag || tags[name].includes(tag)) &&
      (!os || !only || os === only) &&
      [name, t(category), desc, t(desc), ...tags[name].map(t)]
        .join(" ")
        .toLowerCase()
        .includes(q.trim().toLowerCase()),
  );
  const release = useQuery({
    queryKey: ["softwareRelease", selection?.[5]],
    queryFn: () => api.SoftwareRelease(selection![5]!),
    enabled: !!selection?.[5],
    staleTime: (q) => (q.state.data?.reason_code ? 30000 : 600000),
    retry: false,
    refetchOnWindowFocus: false,
  });
  const host = clientHardware();
  const priority = (file: string) => {
    if (system(file) !== (os || host.os)) return 0;
    if (os && os !== host.os) return 1;
    const arch = architecture(file);
    if (arch && arch === architecture(host.arch)) return 3;
    return arch === "Universal" ? 2 : 1;
  };
  const assets = (release.data?.items || [])
    .filter((v) => v.title.toLowerCase().includes(file.trim().toLowerCase()))
    .sort((a, b) => priority(b.title) - priority(a.title));
  return (
    <>
      {detail && (
        <section className="appDetail">
          {quickSearch}
          <button aria-label={t("返回列表")} onClick={() => view(undefined)}>
            ← {t("返回列表")}
          </button>
          <div>
            <svg
              role="img"
              aria-label={detail[0]}
              viewBox="0 0 24 24"
              fill={"#" + detail[1].hex}
            >
              <path d={detail[1].path} />
            </svg>
            <div>
              <h2>{detail[0]}</h2>
              <p>{t(detail[3])}</p>
            </div>
          </div>
          <dl>
            <dt>{t("分类")}</dt>
            <dd>
              {t(detail[2])} · {tags[detail[0]].map(t).join(" · ")}
            </dd>
            <dt>{t("系统")}</dt>
            <dd>{detail[6] || systems.join(" / ")}</dd>
            <dt>{t("官网")}</dt>
            <dd>{detail[4]}</dd>
          </dl>
          <div className="actions">
            <button onClick={() => open(detail[4])}>
              <ExternalLink />
              {t("官网下载")}
            </button>
            {detail[5] && (
              <button
                className="primary"
                onClick={() => {
                  choose(detail);
                  refine("");
                }}
              >
                <Download />
                {t("选择安装包")}
              </button>
            )}
          </div>
        </section>
      )}
      <div className="storeFilters">
        <label>
          <Search />
          <input
            value={q}
            placeholder={t("搜索开源软件")}
            aria-label={t("搜索开源软件")}
            onChange={(e) => type(e.target.value)}
          />
        </label>
        <select
          value={os}
          aria-label={t("系统")}
          onChange={(e) => filter(e.target.value)}
        >
          <option value="">{t("全部系统")}</option>
          {systems.map((s) => (
            <option key={s}>{s}</option>
          ))}
        </select>
        <small>
          {list.length} / {apps.length}
        </small>
      </div>
      <div className="groupTabs">
        {["", ...new Set(apps.map((x) => x[2]))].map((g) => (
          <button
            key={g}
            aria-pressed={g === group}
            onClick={() => {
              pick(g);
              setTag("");
            }}
          >
            {t(g || "全部")}{" "}
            {!q && !tag && !os && (
              <small>{apps.filter((x) => !g || x[2] === g).length}</small>
            )}
          </button>
        ))}
      </div>
      <div className="groupTabs appTopics">
        <b>{t("标签")}</b>
        <button aria-pressed={!tag} onClick={() => setTag("")}>
          {t("全部")}
        </button>
        {[
          ...new Set(
            apps
              .filter((x) => !group || x[2] === group)
              .flatMap((x) => tags[x[0]]),
          ),
        ].map((x) => (
          <button
            key={x}
            aria-pressed={tag === x}
            onClick={() => setTag(tag === x ? "" : x)}
          >
            #{t(x)}
          </button>
        ))}
      </div>
      {!list.length && (
        <button
          onClick={() => {
            pick("");
            setTag("");
            filter("");
            type("");
          }}
        >
          {t("筛选后没有结果")} · {t("清除筛选")}
        </button>
      )}
      <section className="storeGrid">
        {list.map((app) => {
          const [name, icon, category, desc, url, id, only] = app;
          return (
            <article
              key={name}
              onClick={(e) => {
                if (!(e.target as Element).closest("button")) view(app);
              }}
            >
              <svg
                role="img"
                aria-label={name}
                viewBox="0 0 24 24"
                fill={"#" + icon.hex}
              >
                <path d={icon.path} />
              </svg>
              <div>
                <h3>
                  <button className="appTitle" onClick={() => view(app)}>
                    {name}
                  </button>
                </h3>
                <p>{t(desc)}</p>
              </div>
              <div className="appLabels">
                <button
                  onClick={() => {
                    pick(category);
                    setTag("");
                  }}
                >
                  {t(category)}
                </button>
                {tags[name].map((x) => (
                  <button key={x} onClick={() => setTag(tag === x ? "" : x)}>
                    #{t(x)}
                  </button>
                ))}
              </div>
              <small>{only || systems.join(" / ")}</small>
              <div className="storeLinks">
                <button onClick={() => open(url)}>
                  <ExternalLink />
                  {t(id ? "官网" : "官网下载")}
                </button>
                {id && (
                  <button
                    title={t("从 GitHub 获取最新版本")}
                    onClick={() => {
                      choose(app);
                      refine("");
                    }}
                  >
                    <Download />
                    {t("选择安装包")}
                  </button>
                )}
              </div>
            </article>
          );
        })}
        {!list.length && <p>{t("筛选后没有结果")}</p>}
      </section>
      {selection && (
        <dialog
          className="assetPicker"
          ref={(d) => {
            if (d && !d.open) d.showModal();
          }}
          onCancel={() => choose(undefined)}
        >
          <header>
            <h2>
              {selection[0]} {release.data?.generated}
            </h2>
            <button aria-label={t("关闭")} onClick={() => choose(undefined)}>
              <X />
            </button>
          </header>
          <p>
            GitHub Releases · {t("请核对系统和处理器架构")} ·{" "}
            <button onClick={() => open(selection[4])}>
              {t("官网")} <ExternalLink />
            </button>
          </p>
          {!release.isFetching && release.data?.reason_code && (
            <p role="status">
              {t(
                release.data.reason_code === "github_rate_limit"
                  ? "GitHub 请求额度已用完，请稍后重试。"
                  : "无法读取发行版",
              )}{" "}
              {release.data.items?.length
                ? t("下方为内置版本，请核对发布日期。")
                : null}
              <button onClick={() => open(release.data!.message!)}>
                {t("前往官方发行页")} <ExternalLink />
              </button>
            </p>
          )}
          {release.isFetching ? (
            <LoaderCircle className="spin" />
          ) : release.error ? (
            <p>
              {t("无法读取发行版")}{" "}
              <button onClick={() => void release.refetch()}>
                {t("重试")}
              </button>
            </p>
          ) : release.data?.reason_code &&
            !release.data?.items?.length ? null : (
            <>
              <input
                value={file}
                placeholder={t("筛选文件名")}
                onChange={(e) => refine(e.target.value)}
              />
              <div>
                {assets.map((v) => (
                  <button key={v.url} title={v.url} onClick={() => open(v.url)}>
                    <Download />
                    <span>
                      {v.title}
                      {v.info && <code>{v.info}</code>}
                    </span>
                    <small>
                      {[
                        system(v.title),
                        architecture(v.title),
                        priority(v.title) > 1 && t("适合本机"),
                      ]
                        .filter(Boolean)
                        .join(" · ")}{" "}
                      · {(Number(v.size) / 1048576).toFixed(1)} MB
                    </small>
                  </button>
                ))}
                {!assets.length && <p>{t("暂无匹配的安装包")}</p>}
              </div>
            </>
          )}
        </dialog>
      )}
    </>
  );
}
