# 2026-12-17 分类、首次设置与数据库迁移验收

本轮基线为 `c84180af56b2484a71273bf55308a8646169ae7e`。开始时工作区干净，已有迁移截至 `0034_origin_search.sql`。本轮在本地实现和验收，未发布。原有部署和线上数据库保持原样。

## 1. 先区分语言缺失、采集不足和筛选错误

国内测试机只读快照中，已发布记录的单一语言标签分布如下。多语种记录没有计入单一语言列。空数组只说明证据不足。

| 中文 | 英语 | 日语 | 韩语 | 法语 | 葡萄牙语 | 德语 | 俄语 | 意大利语 | 西班牙语 | 泰语 | 空数组 |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 180762 | 4319 | 1464 | 993 | 286 | 142 | 89 | 54 | 35 | 32 | 8 | 89790 |

采集队列当时约 399485 / 400000。标题过短、陌生格式、只有网站语言、目录按字母截断、地区网络差异及待处理队列都会影响可见分布。已有国际网站访问记录不能证明收录了相同比例的国际资源。

`0035_language_revision.sql` 标记旧索引。升级时 `ingest.IndexLanguages` 每批最多处理 1500 条，补缺失索引和旧版空标签，保留已有非空值，重复运行不会反复扫描写入同一批。分类引擎版本升级到 `features-v16`，由原有维护任务处理旧分类。标题、资源文件名、明确的音轨或下载元数据是判断依据，页面语言和界面语言不会被直接当作资源语言。仅有共享汉字且缺乏依据的短标题仍可能未知。

## 2. 资源浏览和首次使用

- 界面语言单选，12 个选项以本地名称展示。资源语言名跟随界面翻译。简繁中文对应同一个 `zh` 资源标签，巴西葡萄牙语对应 `pt`。分类页默认列出全部语言，近期记录中优先展示与界面语言一致的资源。语言在更多筛选中可选，`resource_lang=all` 取消筛选，`resource_lang=und` 查看未知。分类和标签统计按语言分开缓存，更新中仍可能有短暂计数延迟。
- 学段覆盖学前、小学、初中、高中、大学本科、研究生和职业教育，可与学科叠加，例如 `/c/course?resource_lang=zh&level=小学&genre=数学`。增加工程、医学、烹饪、自然科学等主题及书籍、文档、软件和音乐的识别信号。标签有实际命中时显示。
- 页容量移至列表底部，24 至 180 每次递增 4。仅一页时也能修改。隔离库插入 201 条中文书和 1 条英文书，375 像素 Chrome 验证中文三页依次为 100、100、1 条，修改为 180、切换英语及显式全部通过。未复现单页 101 条，已限制返回卡片数。相同标题可能对应多条资源，不能只按标题合并。另用 56 条模拟课程验证选择小学后剩 8 条。
- 设置图标直达 `/admin/settings`。后台独立配置的采集规则保留。新安装的英文向导使用 `.env` 里的 `LR_SETUP_TOKEN` 验证安装者，用户自己选择账号和密码。没有通用口令。已有账号禁止重新初始化。可信环境中的操作步骤见[运维说明](../OPERATIONS.md)。

## 3. 国际来源和证据

0035 验收时去重清单共 37683 个入口，含 983 个固定入口和 36700 个轮换入口。这里统计的是网址，不代表有同样数量的独立域名或可用来源。固定目录优先使用空余队列位置，仍遵循队列上限、来源开关、排除项、robots、限速和冷却。自定义来源模式不加入内置入口。没有向官方转发搜索词，也没有增加默认外部搜索引擎。

| 验证范围 | 实际结果 | 限制 |
| --- | --- | --- |
| 国内网络访问 [Wikimedia](https://dumps.wikimedia.org/jawiki/latest/)、[Tatoeba](https://downloads.tatoeba.org/exports/per_language/eng/)、[OpenSLR](https://www.openslr.org/94/)、[Ubuntu](https://releases.ubuntu.com/24.04/) 和 [Debian](https://cdimage.debian.org/debian-cd/current/amd64/bt-cd/) 的 25 份公开目录 | 25 份页面 HTTP 200。抓取页面后在隔离库回放，产生 117 条直链类记录。11 种界面对应的资源语言均有命中，33 条没有充分语言证据 | 包含直接指向种子文件的链接。没有把种子文件计为磁力链接 |
| 本机公开页面样本，包括 [Arch Linux](https://archlinux.org/download/)、[WikiLingua](https://github.com/esdurmus/Wikilingua)、[Yomitan](https://github.com/MarvNC/yomitan-dictionaries) | 隔离回放提取 11 个 Google Drive、12 个 MediaFire、3 个 Proton Drive、1 个 MEGA、1 个磁力链接 | 统计的是链接，未逐个下载校验 |
| 第二批候选，包括 [UnrealText](https://github.com/longshangbang/UnrealText/blob/master/ReleaseNote.md)、[IndicTrans2](https://github.com/ai4bharat/IndicTrans2) 和 [ManyThings](https://www.manythings.org/anki/) | 回放提取 21 个 Google Drive 链接。双语句对按两个资源语言登记 | 候选样本有重叠可能，不能相加当作独立新增 |
| [Kiwix 发布目录](https://lb.download.kiwix.org/zim/wikipedia/) | 按 11 种语言各抽取 1 个真实磁力描述，校验文件名后回放入库，11 种均有 magnet 记录 | 国内测试机连接此站失败。本机逐份验证不代表单轮会访问 11 次，Worker 每页共用 2 次元数据请求预算 |

公开页面回放使用 `pageLinks → pageCandidates → Pipeline.Ingest`，Kiwix 额外通过 `addKiwixMagnets`。未在真实服务器启动新版 Worker 跑长期采集。没有用本地只读 API 或 MCP 统计实时搜索成功率。未声称有新增实时搜索、分享链接有效率、全网穷举或国内网络可达率保证。

## 4. 数据迁移

使用独立项目和卷运行 Docker Compose PostgreSQL 16、当前代码构建的迁移与 Web 进程。测试中 Worker 容器运行空闲占位进程，避免触发外部采集。新库迁移后管理员数为 0。向导设置与登录通过。使用 `scripts/backup.sh` 导出，增加一条记录后分别尝试截断文件及完整备份。截断文件被拒绝，原 203 条仍在。完整导入后资源和语言行各 202、账号 1、活动会话 0。旧库保留。发现容器启动瞬间可能尚未就绪，在脚本中增加 `/readyz` 等待，复测通过。未实测跨物理主机、跨大版本 PostgreSQL、磁盘不足或高并发切库。

## 5. 回归命令和结果

基线与最终全套均通过 18 个含测试的 Go 包。PostgreSQL 测试使用隔离数据库。分页、管理员初始化、标题、索引升级、教学分类、队列压力和元数据解析测试随代码保留。公开网页原文和临时库未入仓。

```sh
go test -count=1 ./...
go test -count=1 ./internal/ingest ./internal/classify ./internal/worker
go test -count=1 ./internal/web -run 'FirstAdministrator|CategoryLocale|EducationFilters'
go test -count=1 ./internal/crawler -run 'Publisher|Kiwix|ParallelText|InternationalRotation'
LR_CORE_BROWSER=1 go test -timeout 180s -count=1 ./...
go test -race -count=1 ./internal/{web,crawler,ingest,classify,worker}
go vet ./...
node --test internal/acceptance/testdata/poll.test.cjs
for script in scripts/{init,install,backup,restore}.sh; do bash -n "$script"; done
git diff --check
```

浏览器测试需要 Playwright、Chrome 和 `TEST_DATABASE_URL`，只允许指向可创建临时数据库的测试环境。五包竞态检查、静态检查、四个脚本语法检查及 10 项轮询测试通过。

## 6. 后续实机验收入口

待部署获授权后，国内和东京使用同一构建，保留各自设置。先核对 `/readyz` 和账号，再查 `/c/book`、`/c/book?resource_lang=all`、`/c/book?resource_lang=und` 及 `/c/course`。比较部署前、补标后、持续采集 24 小时后的语言分布。按来源区分页面可达、提取到链接、成功发布和检查有效。可用以下只读查询核对标签，不输出标题、关键词或分享地址。

```sql
SELECT coalesce(l.codes, '{}'::text[]) AS language_set, count(*)
FROM resources r LEFT JOIN resource_languages l ON l.resource_id=r.id
WHERE r.status='published'
GROUP BY 1 ORDER BY 2 DESC;
```
