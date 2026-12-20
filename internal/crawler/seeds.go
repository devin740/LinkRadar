package crawler

import (
	_ "embed"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/devin740/LinkRadar/internal/metadata"
)

// Keep previous installations' generated list recognizable. Custom entries
// stay separate from built-ins, including when the latter are switched off.
var originalSeeds = concat(navSeeds, resourceNavSeeds, softwareSeeds, videoSeeds, bookSeeds, gameSeeds,
	courseSeeds, musicSeeds, forumSeeds, searchSeeds, blogSeeds, designSeeds, discoverySeeds, resourceDirectories)

// Public directories and release pages checked from Tokyo. See docs/DISCOVERY.md.
var internationalPages = []string{
	"https://www.emule-project.net/download/",
	"https://www.amule.org/",
	"https://archive.org/details/bittorrent",
	"https://archlinux.org/mirrors/status/",
	"https://www.freedos.org/download/",
	"https://www.videolan.org/vlc/",
	"https://www.slax.org/",
	"https://tails.net/install/download/",
	"https://www.bittorrent.org/",
	"https://wiki.kiwix.org/wiki/Content_in_all_languages",
	"https://wikisource.org/wiki/Wikisource:Languages",
	"https://www.bibebook.com/",
	"https://www.bibliotecanacional.gob.cl/",
	"https://librivox.org/search",
	"https://www.loyalbooks.com/",
	"https://www.audiocite.net/",
	"https://www.litteratureaudio.com/",
	"https://www.hoerspielprojekt.de/",
	"https://www.openbeelden.nl/",
	"https://media.ccc.de/",
	"https://www.ted.com/talks",
	"https://www.openculture.com/freeonlinecourses",
	"https://ocw.mit.edu/search/",
	"https://www.fun-mooc.fr/fr/",
	"https://www.jmooc.jp/",
	"https://www.kmooc.kr/",
	"https://www.gob.mx/aprendemx",
	"https://swayam.gov.in/",
	"https://nptel.ac.in/courses",
	"https://libregamewiki.org/Main_Page",
	"https://supertuxkart.net/Download",
	"https://www.godotengine.org/asset-library/asset",
	"https://fontlibrary.org/",
	"https://opendatahandbook.org/",
	"https://dados.gov.br/",
	"https://data.go.id/",
	"https://opendata.bcb.gov.br/",
	"https://www.tensorflow.org/datasets/catalog/overview",
	"https://www.robots.ox.ac.uk/~vgg/data/",
	"https://cocodataset.org/",
	"https://data.statmt.org/",
	"https://opus.nlpl.eu/",
	"https://commonvoice.mozilla.org/en/datasets",
	"https://www.openslr.org/resources.php",
	"https://www.heise.de/download/",
	"https://www.vector.co.jp/",
	"https://forest.watch.impress.co.jp/",
	"https://www.baixaki.com.br/",
	"https://www.clubic.com/telecharger/",
	"https://www.tamindir.com/",
	"https://www.oldversion.com/",
	"https://curlie.org/World/",
}

// Public library, education, open data and release directories.
var regionalPages = []string{
	"https://data.europa.eu/data/datasets",
	"https://dl.ndl.go.jp/",
	"https://download.blender.org/demo/",
	"https://download.blender.org/release/",
	"https://ftp.heanet.ie/",
	"https://ftp.iij.ad.jp/pub/",
	"https://gutenberg.ca/",
	"https://libregamewiki.org/Free_games",
	"https://litteraturbanken.se/",
	"https://mirror.kakao.com/",
	"https://mirror.linux.org.au/",
	"https://mirror.sjtu.edu.cn/",
	"https://ocw.kyoto-u.ac.jp/",
	"https://releases.ubuntu.com/24.04/",
	"https://runeberg.org/",
	"https://storyweaver.org.in/",
	"https://wolnelektury.pl/katalog/",
	"https://www.africanstorybook.org/",
	"https://www.aozora.gr.jp/index_pages/person_all.html",
	"https://www.aozora.gr.jp/index_pages/whatsnew1.html",
	"https://www.auboutdufil.com/",
	"https://www.computerbase.de/downloads/",
	"https://www.data.gv.at/",
	"https://www.dati.gov.it/",
	"https://www.debian.org/CD/torrent-cd/index.fr.html",
	"https://www.dogmazic.net/",
	"https://www.edx.org/learn",
	"https://www.freem.ne.jp/",
	"https://www.freepascal.org/download.html",
	"https://www.govdata.de/",
	"https://www.mlp.cz/cz/katalog-on-line/eknihy/",
	"https://www.mutopiaproject.org/browse.html",
	"https://www.ndl.go.jp/",
	"https://www.openaire.eu/",
	"https://www.openfootage.net/",
	"https://www.openmandriva.org/downloads/",
	"https://www.portablefreeware.com/",
	"https://www.projectmadurai.org/",
	"https://www.storybookscanada.ca/",
	"https://www.tamilvu.org/",
}

// Scheduling hints only. A host's language is not evidence about a file.
var seedLanguages = func() map[string]string {
	out := map[string]string{}
	for lang, hosts := range map[string]string{
		"en": "archive.org webtorrent.io academictorrents.com fosstorrents.com linuxtracker.org linuxmint.com archlinux.org gutenberg.org librivox.org openculture.com ocw.mit.edu releases.ubuntu.com torrent.fedoraproject.org cdimage.debian.org data.gov standardebooks.org",
		"fr": "bibebook.com audiocite.net litteratureaudio.com fun-mooc.fr",
		"es": "bibliotecanacional.gob.cl gob.mx",
		"de": "heise.de hoerspielprojekt.de media.ccc.de",
		"pt": "dados.gov.br opendata.bcb.gov.br",
		"zh": "sopanya.com 3dmgame.com pan.quark.cn zhihu.com douban.com jianshu.com 36kr.com hellogithub.com oschina.net gitee.com baidu.com",
		"ja": "nyaa.si aozora.gr.jp vector.co.jp forest.watch.impress.co.jp jmooc.jp",
		"ko": "kmooc.kr mirror.kakao.com",
		"ru": "habr.com opennet.ru",
		"it": "dati.gov.it",
		"th": "data.go.th",
	} {
		for _, host := range strings.Fields(hosts) {
			out[host] = lang
		}
	}
	// The built-in Chinese directory and cloud-share lists are curated
	// separately from the global corpus. Respect explicit editions first.
	for _, raw := range concat(navSeeds, resourceNavSeeds) {
		if u, e := url.Parse(raw); e == nil && u.Host != "" {
			h := strings.TrimPrefix(u.Hostname(), "www.")
			if out[h] == "" && h != "curlie.org" {
				out[h] = "zh"
			}
		}
	}
	for _, h := range strings.Fields("cdimage.debian.org cdimage.ubuntu.com netbsd.org archlinux32.org kubuntu.org get.opensuse.org rockylinux.org download.rockylinux.org archive.org mirror.linux.org.au mirrors.kernel.org opendatahandbook.org openslr.org tensorflow.org openculture.com openstax.org standardebooks.org libregamewiki.org supertuxkart.net godotengine.org freebsd.org videolan.org opensource.com digilibraries.com freecodecamp.org") {
		out[strings.ToLower(h)] = "en"
	}
	return out
}()

// Site-level scheduling evidence. Never treat a seed hint as the language
// of a resource, subtitle, release or torrent discovered on that site.
func hostLanguage(host, observed string) string {
	base, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(observed), "_", "-"), "-")
	if base != "" && base != "und" {
		return base
	}
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if code := seedLanguages[host]; code != "" {
		return code
	}
	first, rest, _ := strings.Cut(host, ".")
	switch rest {
	case "wikipedia.org", "wikibooks.org", "wikisource.org", "wikiversity.org", "wikimedia.org", "wiktionary.org", "wikivoyage.org", "wikiquote.org":
		if len(first) == 2 || len(first) == 3 {
			return first
		}
	}
	suffix := host[strings.LastIndexByte(host, '.')+1:]
	switch suffix {
	case "cn", "tw", "hk":
		return "zh"
	case "kr":
		return "ko"
	case "jp":
		return "ja"
	case "uk", "au", "nz", "us", "ie", "edu":
		return "en"
	case "br":
		return "pt"
	case "at":
		return "de"
	case "de", "fr", "es", "it", "pt", "ru", "th":
		return suffix
	}
	return ""
}

func (c Config) preferred(host, observed string) bool {
	return c.PreferredLanguage != "" && hostLanguage(host, observed) == c.PreferredLanguage
}

func seedLanguage(u *url.URL) string {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	for _, e := range editions {
		switch host {
		case "dumps.wikimedia.org":
			if strings.HasPrefix(u.Path, "/"+e.code+"wiki") {
				return e.code
			}
		case "downloads.tatoeba.org":
			if strings.HasPrefix(u.Path, "/exports/per_language/"+e.iso3+"/") {
				return e.code
			}
		case "debian.org":
			if strings.HasSuffix(u.Path, "."+e.code+".html") {
				return e.code
			}
		case "curlie.org", "commonvoice.mozilla.org", "khanacademy.org":
			if strings.HasPrefix(u.Path, "/"+e.code+"/") {
				return e.code
			}
		}
	}
	return hostLanguage(host, "")
}

func (c Config) preferredSeed(u *url.URL) bool {
	return c.PreferredLanguage != "" && seedLanguage(u) == c.PreferredLanguage
}

// SeedLanguageCounts reports entry URLs, not a count of independent hosts.
func (c Config) SeedLanguageCounts(observed map[string]string) map[string]int {
	counts := map[string]int{}
	for _, raw := range c.AllSeeds() {
		code := ""
		if u, err := url.Parse(raw); err == nil {
			code = seedLanguage(u)
			// Preserve explicit path and subdomain editions. For general
			// entries prefer the observed homepage to the domain hint.
			key := HostKey(u)
			if code == "" || code == hostLanguage(key, "") {
				code = hostLanguage(key, observed[key])
			}
		}
		if code == "" {
			code = "und"
		}
		counts[code]++
	}
	return counts
}

var fixedSeeds = concat(publisherPages, metadata.WebSeeds, regionalPages, internationalPages, globalDirectories, originalSeeds, directoryHubs)

//go:embed domains.txt
var domainList string

// Language editions of Wikimedia educational projects. Rotate with the registry
// so one family of sites does not displace independent domains in every batch.
//
//go:embed learning.txt
var learningList string

var registrySeeds = func() []string {
	hosts := strings.Fields(domainList)
	for i, host := range hosts {
		hosts[i] = "https://" + host + "/"
	}
	// Interleave the language editions across the week, excluding any
	// domains that a later registry refresh happens to add.
	editions := strings.Fields(learningList)
	mixed := make([]string, 0, len(hosts)+len(editions))
	for i := range rotationHours {
		mixed = append(mixed, hosts[i*len(hosts)/rotationHours:(i+1)*len(hosts)/rotationHours]...)
		mixed = append(mixed, editions[i*len(editions)/rotationHours:(i+1)*len(editions)/rotationHours]...)
	}
	fixed := make(map[string]bool, len(fixedSeeds))
	for _, seed := range fixedSeeds {
		fixed[seed] = true
	}
	return slices.DeleteFunc(concat(mixed), func(raw string) bool { return fixed[raw] })
}()

// DefaultSeeds is the full inventory for counts. Scheduling uses seedsAt.
var DefaultSeeds = concat(fixedSeeds, registrySeeds)

// Split the snapshot over a week. Restarts in the same hour revisit the same
// slice, so the frontier's existing freshness check also prevents bursts.
const rotationHours = 7 * 24

// RotationHours is the interval over which all registry slices are scheduled.
const RotationHours = rotationHours

func (c Config) seedsAt(now time.Time) []string {
	i := int(now.UTC().Unix() / 3600 % rotationHours)
	seeds := concat(c.CustomSeeds(), fixedSeeds, registrySeeds[i*len(registrySeeds)/rotationHours:(i+1)*len(registrySeeds)/rotationHours])
	if c.NoBuiltinSeeds {
		seeds = c.AllSeeds()
	}
	if c.PreferredLanguage == "" {
		return seeds
	}
	// Spread each class through the bounded admission window. Keep
	// English present even if the selected language has a large backlog.
	var chosen, english, other []string
	for _, raw := range seeds {
		u, err := url.Parse(raw)
		lang := ""
		if err == nil {
			lang = seedLanguage(u)
		}
		switch lang {
		case c.PreferredLanguage:
			chosen = append(chosen, raw)
		case "en":
			english = append(english, raw)
		default:
			other = append(other, raw)
		}
	}
	out := make([]string, 0, len(seeds))
	for len(out) < len(seeds) {
		n := min(2, len(chosen))
		out = append(out, chosen[:n]...)
		chosen = chosen[n:]
		if len(english) > 0 {
			out = append(out, english[0])
			english = english[1:]
		}
		if len(other) > 0 {
			out = append(out, other[0])
			other = other[1:]
		}
	}
	return out
}

// CustomSeeds strips only the exact legacy default list, never edited lists.
func (c Config) CustomSeeds() []string {
	if !c.NoBuiltinSeeds && slices.Equal(c.Seeds, originalSeeds) {
		return nil
	}
	return c.Seeds
}

// web directories (网址导航)
var navSeeds = []string{
	"https://www.hao123.com/", "https://hao.360.com/", "https://www.2345.com/", "https://123.sogou.com/", "https://hao.qq.com/",
	"https://www.114la.com/", "https://www.265.com/", "https://www.1616.net/", "https://www.9991.com/", "https://www.lvse.com/",
	"https://www.dh818.com/", "https://www.92to.com/", "https://www.0460.com/", "https://www.duba.com/", "https://www.2345.cn/",
	"https://www.hao224.com/", "https://www.uc123.com/", "https://www.hao6v.cc/", "https://www.ttdh.cn/", "https://www.kuzhan.com/",
	"https://www.webkaka.com/", "https://www.dmoz.cn/", "https://www.chinaz.com/", "https://top.chinaz.com/", "https://www.alexa.cn/",
	"https://www.ruiwen.com/", "https://www.links.cn/", "https://www.tool.lu/", "https://www.toolnb.com/", "https://www.ailinks.cn/",
	"https://www.mfdh.cn/", "https://www.123apps.com/", "https://www.jianshu.com/", "https://www.zhihu.com/", "https://www.douban.com/",
	"https://curlie.org/zh/", "https://www.yuque.com/", "https://www.ifanr.com/", "https://sspai.com/", "https://www.36kr.com/",
}

// resource navigation and netdisk resource sites (资源导航、网盘资源站)
var resourceNavSeeds = []string{
	"https://www.ahhhhfs.com/", "https://www.zxki.cn/", "https://www.yunpanziyuan.xyz/", "https://www.xiongdipan.com/", "https://www.dalipan.com/",
	"https://www.funletu.com/", "https://www.upyunso.com/", "https://www.haitunsou.com/", "https://www.melost.cn/", "https://miosou.cc/",
	"https://www.yunso.net/", "https://sopanya.com/", "https://www.leso.cc/", "https://www.misoso.cc/", "https://1.star2.cn/",
	"https://www.kuakeba.com/", "https://www.qkpan.com/", "https://www.uukk.cc/", "https://www.ziyuanpan.com/", "https://www.panziyuan.cn/",
	"https://www.quarkpan.com/", "https://www.aliyundrive.net/", "https://www.yunpan1.com/", "https://www.jikeso.com/", "https://www.zhaoziyuan.la/",
	"https://www.uuxiazai.com/", "https://www.pan58.com/", "https://www.ziyuanku.com/", "https://www.ziyuanwu.com/", "https://www.zyshare.cn/",
	"https://www.wanyunpan.com/", "https://www.kkpan.com/", "https://www.yiso.fun/", "https://www.liupan.cc/", "https://www.niupan.net/",
	"https://www.pan666.cn/", "https://www.ttpan.cc/", "https://www.yunpanjingling.com/", "https://www.mmpan.cn/", "https://www.pan.la/",
	"https://www.qianfan.tv/", "https://www.zyfx8.cn/", "https://www.fenxiangba.net/", "https://www.zyw8.cn/", "https://www.ziyuan.tv/",
	"https://www.ziyuanba.com/", "https://www.shareziyuan.com/", "https://www.ruyiziyuan.com/", "https://www.52ziyuan.com/", "https://www.zykjw.cn/",
}

// software download sites and software blogs
var softwareSeeds = []string{
	"https://www.appinn.com/", "https://www.iplaysoft.com/", "https://www.ghxi.com/", "https://www.423down.com/", "https://www.52pojie.cn/",
	"https://www.dayanzai.me/", "https://www.luochenzhimu.com/", "https://www.weidown.com/", "https://www.xiazaiba.com/", "https://www.xitongzhijia.net/",
	"https://www.downkuai.com/", "https://www.onlinedown.net/", "https://www.pcsoft.com.cn/", "https://www.duote.com/", "https://www.crsky.com/",
	"https://www.orsoon.com/", "https://www.xue51.com/", "https://www.xz7.com/", "https://www.pc6.com/", "https://www.cr173.com/",
	"https://www.greenxf.com/", "https://www.xpgod.com/", "https://www.uzzf.com/", "https://www.mydown.com/", "https://www.newasp.net/",
	"https://www.jb51.net/", "https://xiazai.zol.com.cn/", "https://www.yxssp.com/", "https://www.zdfans.com/", "https://488.run/",
	"https://www.lanzou.com/", "https://www.portablesoft.org/", "https://www.dkxz.com/", "https://www.downza.cn/", "https://www.33lc.com/",
	"https://www.ddooo.com/", "https://www.mairuan.com/", "https://www.xiaobaixitong.com/", "https://www.ithome.com/", "https://www.landian.vip/",
	"https://www.lrepacks.net/", "https://www.portableapps.com/", "https://www.softpedia.com/", "https://www.majorgeeks.com/", "https://filehippo.com/",
	"https://www.fosshub.com/", "https://sourceforge.net/", "https://alternativeto.net/", "https://www.snapfiles.com/", "https://www.techspot.com/downloads/",
	"https://www.neowin.net/software/", "https://www.softonic.com/", "https://www.filehorse.com/", "https://www.uptodown.com/", "https://www.apkmirror.com/",
	"https://f-droid.org/", "https://www.apkpure.com/", "https://www.coolapk.com/", "https://www.wandoujia.com/", "https://sj.qq.com/",
}

// movies, TV and anime resource sites
var videoSeeds = []string{
	"https://www.dygang.tv/", "https://www.xb6v.com/", "https://www.dytt8.net/", "https://www.dy2018.com/", "https://www.ygdy8.com/",
	"https://www.66ys.tv/", "https://www.piaohua.com/", "https://www.dydytt.net/", "http://www.1lou.me/", "https://www.gaoqing.la/",
	"https://www.domp4.cc/", "https://www.xiaopian.com/", "https://www.btbtt12.com/", "https://www.bttwo.org/", "https://www.mp4us.com/",
	"https://www.zxzjhd.com/", "https://ddys.io/", "https://susuifa.com/", "https://www.5266ys.net/", "https://www.btbtlb.com/",
	"https://dyyjpro.com/", "https://www.gying.net/", "https://www.hdmoli.pro/", "https://www.kpkuang.fun/", "https://www.libvio.mov/",
	"http://www.mihdr.top/", "http://kkv.q-23.cn/", "https://xykmovie.com/", "https://www.hdhome.org/", "https://www.hdarea.co/",
	"https://www.bt-tt.com/", "https://www.btdx8.com/", "https://www.bd2020.com/", "https://www.yinfans.me/", "https://www.mkvking.com/",
	"https://www.acgndog.com/", "https://share.dmhy.org/", "https://www.mikanani.me/", "https://bangumi.moe/", "https://acg.rip/",
	"https://www.comicat.org/", "https://www.kisssub.org/", "https://www.miobt.com/", "https://www.36dm.club/", "https://www.agedm.org/",
	"https://www.yhdmp.net/", "https://www.dmla.cc/", "https://www.zzzfun.com/", "https://www.ysgc.cc/", "https://www.cupfox.app/",
	"https://www.douban.com/doulist/", "https://movie.douban.com/", "https://www.imdb.com/chart/top/", "https://www.themoviedb.org/",
	"https://www.subhd.tv/", "https://www.zimuku.org/", "https://assrt.net/", "https://www.opensubtitles.org/",
}

// books and documents
var bookSeeds = []string{
	"https://www.zxcs.info/", "https://www.99csw.com/", "https://sobooks.cc/", "https://www.jiumodiary.com/", "https://www.kindleren.com/",
	"https://www.ixinqing.com/", "https://www.ebookhunter.cn/", "https://www.book123.info/", "https://www.yabook.org/", "https://www.shuyy8.cc/",
	"https://www.qisuu.la/", "https://www.txt80.com/", "https://www.zhishikoo.com/", "https://www.ePUBw.com/", "https://www.liulanqi.cc/",
	"https://www.docin.com/", "https://www.doc88.com/", "https://wenku.baidu.com/", "https://max.book118.com/", "https://www.renrendoc.com/",
	"https://www.gutenberg.org/", "https://standardebooks.org/", "https://openlibrary.org/", "https://archive.org/details/texts", "https://www.manybooks.net/",
	"https://www.feedbooks.com/publicdomain", "https://www.smashwords.com/books/category/1/newest/0/free/any", "https://librivox.org/", "https://www.planetebook.com/",
}

// games
var gameSeeds = []string{
	"https://www.3dmgame.com/", "https://www.gamersky.com/", "https://www.ali213.net/", "https://www.yxdown.com/", "https://www.9game.cn/",
	"https://www.18183.com/", "https://www.ign.com.cn/", "https://www.youxiduo.com/", "https://www.k73.com/", "https://www.xiaoheihe.cn/",
	"https://www.gamekuaibao.com/", "https://www.yxbao.com/", "https://www.xdowns.com/", "https://www.downcc.com/", "https://www.gao7.com/",
	"https://itch.io/games/free", "https://www.gog.com/en/games?priceRange=0,0", "https://opengameart.org/", "https://www.indiedb.com/", "https://www.moddb.com/",
	"https://store.steampowered.com/genre/Free%20to%20Play/", "https://www.nexusmods.com/", "https://www.myabandonware.com/", "https://www.retrogames.cz/",
}

// courses and learning
var courseSeeds = []string{
	"https://www.51zxw.net/", "https://www.icourse163.org/", "https://www.imooc.com/", "https://www.xuetangx.com/", "https://open.163.com/",
	"https://www.zxx.edu.cn/", "https://www.smartedu.cn/", "https://www.runoob.com/", "https://www.w3school.com.cn/", "https://www.liaoxuefeng.com/",
	"https://www.kaoyan.com/", "https://www.gwy.com/", "https://www.zikao365.com/", "https://www.hxw.org.cn/", "https://www.exam8.com/",
	"https://www.ruanyifeng.com/blog/", "https://www.coursera.org/", "https://www.edx.org/", "https://ocw.mit.edu/", "https://www.khanacademy.org/",
	"https://www.freecodecamp.org/", "https://www.classcentral.com/", "https://www.theodinproject.com/", "https://cs50.harvard.edu/x/",
}

// music and audio
var musicSeeds = []string{
	"https://www.hifini.com/", "https://www.sq688.com/", "https://www.musicool.cn/", "https://www.51ape.com/", "https://www.lrcgc.com/",
	"https://www.ximalaya.com/", "https://www.lizhi.fm/", "https://www.qingting.fm/", "https://www.tingshuge.com/", "https://www.ting55.com/",
	"https://freemusicarchive.org/", "https://musopen.org/", "https://ccmixter.org/", "https://www.jamendo.com/", "https://incompetech.com/",
	"https://www.free-stock-music.com/", "https://pixabay.com/music/", "https://archive.org/details/audio",
}

// forums and communities where resources are shared
var forumSeeds = []string{
	"https://www.hostloc.com/", "https://www.v2ex.com/", "https://www.right.com.cn/forum/", "https://www.chiphell.com/", "https://bbs.nga.cn/",
	"https://www.mtbbs.com/", "https://www.dospy.com/", "https://www.pcbeta.com/", "https://bbs.kafan.cn/", "https://www.52pojie.cn/forum.php",
	"https://www.lkong.com/", "https://bbs.tianya.cn/", "https://tieba.baidu.com/", "https://www.douban.com/group/", "https://www.zhihu.com/topics",
	"https://linux.do/", "https://www.nodeseek.com/", "https://hostloc.com/forum.php", "https://www.txrjy.com/", "https://www.vfxbbs.cn/",
	"https://www.reddit.com/r/opendirectories/", "https://www.reddit.com/r/DataHoarder/", "https://www.reddit.com/r/FREEMEDIAHECKYEAH/wiki/index/",
	"https://news.ycombinator.com/",
}

// magnet / torrent indexes of open content and Linux distributions
var searchSeeds = []string{
	"https://distrowatch.com/", "https://linuxtracker.org/", "https://academictorrents.com/", "https://www.legittorrents.info/",
	"https://webtorrent.io/free-torrents", "https://www.publicdomaintorrents.info/", "https://archive.org/", "https://www.debian.org/CD/torrent-cd/",
	"https://ubuntu.com/download/alternative-downloads", "https://archlinux.org/download/", "https://getfedora.org/", "https://www.linuxmint.com/download.php",
	"https://mirrors.tuna.tsinghua.edu.cn/", "https://mirrors.aliyun.com/", "https://mirrors.ustc.edu.cn/", "https://mirrors.163.com/",
	"https://msdn.itellyou.cn/", "https://next.itellyou.cn/", "https://www.imsdn.cn/", "https://hellowindows.cn/",
}

// personal resource blogs and aggregators
var blogSeeds = []string{
	"https://www.iyouhun.com/", "https://www.ruancan.com/", "https://www.mpyit.com/", "https://www.yunqishi.net/", "https://www.zhutix.com/",
	"https://www.lzu.cc/", "https://www.mrdoc.pro/", "https://www.wmzhe.com/", "https://www.yaoyao.vip/", "https://www.sixyin.com/",
	"https://www.fczbl.vip/", "https://www.bilibili.com/read/home", "https://www.nicetool.net/", "https://www.mfzy.cc/", "https://www.dmzj.com/",
	"https://www.tiantianquan.xyz/", "https://www.wmpic.me/", "https://www.youbaicai.com/", "https://www.lhndm.com/", "https://www.huodong.org/",
	"https://www.taoxiaoyao.com/", "https://www.dongxiao.vip/", "https://www.zztuku.com/", "https://www.xiaoyuzhoufm.com/", "https://www.52hrtt.com/",
}

// design assets, fonts, images, datasets
var designSeeds = []string{
	"https://www.zcool.com.cn/", "https://www.uisdc.com/", "https://www.58pic.com/", "https://www.ooopic.com/", "https://www.nipic.com/",
	"https://www.iconfont.cn/", "https://www.fonts.net.cn/", "https://www.qiuziti.com/", "https://www.zitijia.com/", "https://www.mianfeiziti.com/",
	"https://www.dafont.com/", "https://www.fontsquirrel.com/", "https://fonts.google.com/", "https://www.pexels.com/", "https://unsplash.com/",
	"https://pixabay.com/", "https://www.freepik.com/", "https://www.flaticon.com/", "https://www.kaggle.com/datasets", "https://data.gov/",
	"https://zenodo.org/", "https://figshare.com/", "https://huggingface.co/datasets", "https://www.tianchi.aliyun.com/dataset", "https://opendata.sz.gov.cn/",
}

// Multilingual discovery hubs and directories.
var directoryHubs = []string{
	"https://curlie.org/", "https://www.dmoz-odp.org/", "https://alternativeto.net/", "https://www.producthunt.com/", "https://github.com/sindresorhus/awesome",
	"https://www.commonsense.org/", "https://www.wikipedia.org/", "https://commons.wikimedia.org/", "https://www.mediafire.com/", "https://mega.io/",
	"https://www.4shared.com/", "https://www.reddit.com/r/Piracy/wiki/megathread/", "https://www.reddit.com/r/opensource/", "https://www.reddit.com/r/linux/",
	"https://www.reddit.com/r/freebies/", "https://www.reddit.com/r/FreeGameFindings/", "https://www.reddit.com/r/ebooks/", "https://www.reddit.com/r/datasets/",
	"https://lemmy.world/", "https://www.mobilism.org/", "https://www.myanonamouse.net/", "https://torrentfreak.com/", "https://www.techradar.com/",
	"https://www.makeuseof.com/", "https://lifehacker.com/", "https://www.howtogeek.com/", "https://www.ghacks.net/", "https://www.bleepingcomputer.com/download/",
}

func concat(lists ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lists {
		for _, s := range l {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// Public directories, release indexes and research archives. The crawler
// still checks each site's policy and budgets before admitting detail pages.
var discoverySeeds = []string{
	"https://lemonto.top/", "https://www.melost.cn/doc/", "https://www.quarktv.com/",
	"https://mikanani.me/", "https://www.torrentdownloads.pro/", "https://www.anirena.com/",
	"https://fosstorrents.com/", "https://bt.etree.org/", "https://www.jamendo.com/start",
	"https://libre.fm/", "https://archive.org/details/software", "https://archive.org/details/opensource_movies",
	"https://archive.org/details/opensource_audio", "https://archive.org/details/opensource", "https://archive.org/details/etree",
	"https://www.linuxtracker.org/", "https://www.oschina.net/project", "https://hellogithub.com/",
	"https://www.ruanyifeng.com/blog/weekly/", "https://www.libhunt.com/", "https://opensource.com/",
	"https://opensourcealternative.to/", "https://www.opensourceagenda.com/", "https://awesomeopensource.com/",
	"https://awesome-selfhosted.net/", "https://selfh.st/apps/", "https://www.opensourceforu.com/",
	"https://www.linux-apps.com/", "https://flathub.org/", "https://snapcraft.io/store",
	"https://f-droid.org/packages/", "https://portableapps.com/apps", "https://apps.kde.org/",
	"https://apps.gnome.org/", "https://www.freebsd.org/where/", "https://www.openbsd.org/ftp.html",
	"https://www.netbsd.org/mirrors/", "https://alpinelinux.org/downloads/", "https://www.gentoo.org/downloads/",
	"https://nixos.org/download/", "https://www.kali.org/get-kali/", "https://rockylinux.org/download",
	"https://almalinux.org/get-almalinux/", "https://tails.net/install/", "https://www.qubes-os.org/downloads/",
	"https://linuxmint.com/download_all.php", "https://torrent.fedoraproject.org/", "https://releases.ubuntu.com/",
	"https://cdimage.debian.org/debian-cd/current/amd64/bt-cd/", "https://www.gnome.org/", "https://www.deepin.org/zh/download/",
	"https://www.openkylin.top/download/", "https://mirrors.sjtug.sjtu.edu.cn/", "https://mirrors.bfsu.edu.cn/",
	"https://mirrors.dotsrc.org/", "https://mirror.math.princeton.edu/pub/", "https://mirrors.edge.kernel.org/",
	"https://data.europa.eu/", "https://data.gov.uk/", "https://data.nasa.gov/",
	"https://dataverse.harvard.edu/", "https://data.mendeley.com/", "https://registry.opendata.aws/",
	"https://archive.ics.uci.edu/datasets", "https://commoncrawl.org/get-started", "https://download.geofabrik.de/",
	"https://planet.openstreetmap.org/", "https://datasetsearch.research.google.com/", "https://opendatalab.com/",
	"https://www.modelscope.cn/datasets", "https://www.openml.org/", "https://www.cs.toronto.edu/~kriz/cifar.html",
	"https://datahub.io/", "https://data.gov.tw/", "https://www.gutenberg.org/ebooks/",
	"https://standardebooks.org/ebooks", "https://www.globalgreyebooks.com/", "https://www.openculture.com/freeaudiobooks",
	"https://www.gutenberg.ca/", "https://www.aozora.gr.jp/", "https://www.gushiwen.cn/",
	"https://www.digilibraries.com/", "https://openstax.org/subjects", "https://www.oapen.org/",
	"https://www.doabooks.org/", "https://oli.cmu.edu/", "https://online.stanford.edu/free-courses",
	"https://www.saylor.org/", "https://www.freecodecamp.org/news/", "https://open.umn.edu/opentextbooks/",
	"https://www.kenney.nl/assets", "https://polyhaven.com/", "https://ambientcg.com/",
	"https://www.fontshare.com/", "https://www.fontsquirrel.com/fonts/list/popular", "https://www.1001fonts.com/",
	"https://www.theleagueofmoveabletype.com/", "https://www.freesound.org/", "https://www.soundhelix.com/audio-examples",
	"https://www.chosic.com/free-music/all/", "https://freemidi.org/", "https://www.mutopiaproject.org/",
	"https://www.blender.org/download/demo-files/", "https://www.blender.org/about/projects/", "https://studio.blender.org/films/",
	"https://media.xiph.org/",
}

// Cross-category starting points for finding resource hosts and detail pages.
// Dedicated adapters already follow XCili listings and Anime Tosho feeds.
var resourceDirectories = []string{
	// Cloud sharing and resource directories
	"https://www.pansousuo.com/c", "https://www.cclme.cn/dirs", "https://wangpanjishi.com/",
	"https://wangpansou.net/", "https://lepanso.com/", "https://www.gjnav.cn/wsc/wpss/",
	"https://www.kuafuzy.org/", "https://www.kuakeq.com/", "https://www.mzxj.cn/",
	"https://www.ecyabc.com/ranking/", "https://www.xuebapan.com/", "https://www.ypojie.com/",
	// Torrent catalogues and open distribution mirrors
	"https://tools.miku.ac/t/bt-search", "https://www.jtorrent.net/torrenting/official-linux-distro-torrents", "https://nyaa.si/",
	"https://torrent.ubuntu.com/releases/", "https://fedoraproject.org/misc/", "https://download.opensuse.org/distribution/",
	"https://www.mageia.org/en/downloads/", "https://manjaro.org/products/download/x86", "https://xubuntu.org/download/",
	"https://ubuntustudio.org/download/", "https://ubuntu-mate.org/download/", "https://distrosea.com/",
	"https://distrowatch.com/dwres.php?resource=bittorrent", "https://www.debian.org/mirror/list", "https://voidlinux.org/download/",
	"https://www.linuxliteos.com/download.php", "https://www.linuxmint.com/mirrors.php", "https://www.fosshub.com/Operating-Systems.html",
	"https://mirrors.hust.edu.cn/", "https://mirrors.sustech.edu.cn/", "https://mirrors.zju.edu.cn/",
	"https://lug.org.cn/doku.php?id=china-edu-open-source-mirrors",
	// Public data, archives and research repositories
	"https://www.re3data.org/", "https://opendoar.ac.uk/", "https://www.vizzie.org/portals/",
	"https://www.shujujishi.com/nav", "https://udu.org.cn/category/open-data-portal", "https://www.data.gov.au/",
	"https://data.gov.sg/", "https://data.gov.hk/en/", "https://open.canada.ca/en/open-data",
	"https://www.data.gouv.fr/", "https://ourworldindata.org/", "https://download.bbbike.org/osm/bbbike/",
	"https://www.naturalearthdata.com/downloads/", "https://data.usgs.gov/", "https://www.ncei.noaa.gov/",
	"https://www.data.go.kr/", "https://www.nature.com/sdata/policies/repositories", "https://datadryad.org/",
	"https://www.icpsr.umich.edu/", "https://commons.wikimedia.org/wiki/Commons:Database_download", "https://dumps.wikimedia.org/",
	"https://www.openstreetmap.org/export", "https://www.data.ac.cn/", "https://www.scidb.cn/",
	"https://data.beijing.gov.cn/",
	// Open software, public code and application catalogues
	"https://osradar.cn/", "https://git.sd.cn/", "https://selfhosthub.dev/",
	"https://enlisted.directory/", "https://awesome.ecosyste.ms/", "https://open-awesome.com/",
	"https://www.libreoffice.org/download/download-libreoffice/", "https://archlinux.org/packages/", "https://www.osgeo.org/projects/",
	"https://www.fosslinux.com/", "https://pypi.org/", "https://pkg.go.dev/",
	"https://www.ruby-toolbox.com/", "https://formulae.brew.sh/", "https://winlibs.com/",
	"https://sourcehut.org/", "https://awesome-go.com/", "https://www.trackawesomelist.com/",
	// Open books, educational materials and documents
	"https://open.bccampus.ca/", "https://opentextbc.ca/", "https://www.merlot.org/merlot/",
	"https://libretexts.org/", "https://open.umn.edu/opentextbooks/subjects", "https://www.openculture.com/free_ebooks",
	"https://www.gutenberg.org/ebooks/offline_catalogs.html", "https://standardebooks.org/feeds", "https://en.wikisource.org/",
	"https://zh.wikisource.org/", "https://www.fadedpage.com/", "https://books.google.com/",
	"https://www.digitalbook.io/", "https://www.shuge.org/", "https://www.nlc.cn/",
	"https://www.ancientbooks.cn/",
	// Courses and teaching materials
	"https://oyc.yale.edu/", "https://www.opencourselibrary.org/", "https://learn.microsoft.com/en-us/training/",
	"https://developers.google.com/learn", "https://www.openintro.org/", "https://www.skillscommons.org/",
	"https://teachingcommons.us/", "https://www.oeglobal.org/", "https://openlearning.mit.edu/",
	"https://nptel.ac.in/courses/", "https://www.coursera.org/courses?query=free", "https://www.opentextbookstore.com/",
	"https://www.learncpp.com/",
	// Audio, music and sound effects
	"https://clr.fm/music/", "https://www.soundjay.com/", "https://freesound.org/",
	"https://mixkit.co/free-sound-effects/", "https://www.zapsplat.com/", "https://sampleswap.org/",
	"https://philharmonia.co.uk/resources/sound-samples/", "https://www.pianobook.co.uk/", "https://www.openmusicarchive.org/",
	"https://www.mfiles.co.uk/", "https://imslp.org/wiki/Main_Page", "https://www.musicscreen.org/",
	"https://www.bbc.co.uk/sounds/podcasts",
	// Video archives and film libraries
	"https://www.nasa.gov/multimedia/", "https://www.wildscreen.org/", "https://www.documentaryheaven.com/",
	"https://guides.libraries.psu.edu/filmarchives",
	// Game downloads and development assets
	"https://libregamewiki.org/", "https://www.openttd.org/downloads/openttd-releases/latest", "https://www.wesnoth.org/",
	"https://www.freeciv.org/", "https://play0ad.com/download/", "https://freegamer.blogspot.com/",
	"https://freedroid.org/", "https://craftpix.net/freebies/", "https://quaternius.com/",
	"https://www.gamedevmarket.net/", "https://www.openra.net/download/", "https://godotengine.org/asset-library/asset",
	// Fonts, illustration, photography and 3D
	"https://www.nextgenrungames.com/free-assets", "https://www.blendswap.com/", "https://www.cgbookcase.com/",
	"https://www.textures.com/", "https://3dtextures.me/", "https://www.svgrepo.com/",
	"https://openclipart.org/", "https://undraw.co/illustrations", "https://www.opendoodles.com/",
	"https://www.openpeeps.com/", "https://www.rijksmuseum.nl/en/collection", "https://www.100font.com/",
	"https://www.maoken.com/", "https://www.fonts.net.cn/commercial-free-32767/fonts-zh-1.html", "https://lucide.dev/icons/",
	"https://tabler.io/icons", "https://iconoir.com/",
}

// Additional entry points across regions. Discovery follows links and feeds
// using the same per-host budgets and robots checks as other sites.
var globalDirectories = []string{
	// Distribution, package and mirror indexes
	"https://www.netbsd.org/mirrors/torrents/",
	"https://endeavouros.com/download/",
	"https://cdimage.debian.org/debian-cd/current/amd64/bt-dvd/",
	"https://releases.ubuntu.com/noble/",
	"https://cdimage.ubuntu.com/kubuntu/releases/",
	"https://archlinux.org/mirrors/",
	"https://www.archlinux32.org/download/",
	"https://get.opensuse.org/tumbleweed/",
	"https://torrents.artixlinux.org/",
	"https://ubuntubudgie.org/downloads/",
	"https://kubuntu.org/getkubuntu/",
	"https://www.parrotsec.org/download/",
	"https://www.bodhilinux.com/download/",
	"https://www.linuxfromscratch.org/mirrors.html",
	"https://download.rockylinux.org/pub/rocky/",
	"https://mirrors.almalinux.org/",
	"https://mirrors.kernel.org/",
	"https://ftp.jaist.ac.jp/pub/",
	"https://ftp.tsukuba.wide.ad.jp/Linux/",
	"https://ftp.kaist.ac.kr/",
	"https://mirror.aarnet.edu.au/",
	"https://mirror.kumi.systems/",
	"https://mirror.csclub.uwaterloo.ca/",
	"https://mirrorservice.org/",
	"https://ftp.fau.de/",
	"https://ftp.nluug.nl/",
	// Open collections, geographic and scientific data
	"https://academictorrents.com/collections.php",
	"https://planet.openstreetmap.org/pbf/",
	"https://dumps.wikimedia.org/backup-index.html",
	"https://dumps.wikimedia.org/other/",
	"https://data.europa.eu/en",
	"https://www.data.gov.uk/",
	"https://data.gov.au/",
	"https://www.e-stat.go.jp/",
	"https://www.ebi.ac.uk/ena/browser/home",
	"https://www.ncei.noaa.gov/access",
	"https://opendata.cern.ch/",
	"https://openalex.org/",
	// Libraries, textbooks and education
	"https://www.ndl.go.jp/dlib/standards/opendataset",
	"https://www.nijl.ac.jp/",
	"https://www.edrdg.org/wiki/index.php/JMdict-EDICT_Dictionary_Project",
	"https://www.ebooksgratuits.com/",
	"https://wolnelektury.pl/",
	"https://www.dbnl.org/",
	"https://www.cervantesvirtual.com/",
	"https://www.gutenberg.net.au/",
	"https://www.childrenslibrary.org/",
	"https://library.oapen.org/",
	"https://www.wikibooks.org/",
	"https://ocw.mit.edu/resource_collections/open-textbooks/",
	"https://openstax.org/higher-education",
	"https://pressbooks.directory/",
	// Film, music and art
	"https://orange.blender.org/download/",
	"https://peach.blender.org/download/",
	"https://durian.blender.org/download/",
	"https://mango.blender.org/download/",
	"https://download.blender.org/demo/movies/",
	"https://www.loc.gov/free-to-use/public-domain-films-from-the-national-film-registry/",
	"https://www.filmpreservation.org/preserved-films/screening-room",
	"https://www.nfb.ca/",
	"https://www.europeanfilmgateway.eu/",
	"https://images.nasa.gov/",
	"https://incompetech.com/music/royalty-free/music.html",
	"https://www.jamendo.com/explore",
	"https://archive.org/details/audio_bookspoetry",
	"https://archive.org/details/feature_films",
	"https://archive.org/details/softwarelibrary",
	"https://www.artic.edu/collection",
	"https://www.getty.edu/art/collection/",
	// Games, tools, source and assets
	"https://osgameclones.com/",
	"https://www.supertuxkart.net/Download",
	"https://www.supertux.org/download",
	"https://www.scummvm.org/games/",
	"https://www.luanti.org/downloads/",
	"https://www.hedgewars.org/download.html",
	"https://xonotic.org/download/",
	"https://www.freecol.org/download.html",
	"https://opengameart.org/art-search-advanced",
	"https://polyhaven.com/models",
	"https://polyhaven.com/hdris",
	"https://ambientcg.com/list",
	"https://fonts.google.com/noto",
	"https://www.gnu.org/software/software.html",
	"https://download.kde.org/stable/",
	"https://download.gnome.org/sources/",
	"https://download.documentfoundation.org/libreoffice/stable/",
	"https://download.videolan.org/pub/",
	"https://archive.mozilla.org/pub/",
	"https://www.freshports.org/",
	"https://packages.debian.org/stable/",
	"https://packages.ubuntu.com/",
	"https://f-droid.org/en/packages/",
	"https://formulae.brew.sh/formula/",
	"https://codeberg.org/explore/repos",
	"https://www.gnu.org/prep/ftp.html",
	"https://projects.apache.org/projects.html",
}
