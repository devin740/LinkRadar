package crawler

// DefaultSeeds are the crawler's starting points: web directories (pages that link to very
// many websites) and websites known to publish netdisk/magnet resources, whose links lead to
// more of them. Operators edit the list in 管理后台 → 网址库.
var DefaultSeeds = []string{
	// web directories
	"https://www.hao123.com/", "https://hao.360.com/", "https://www.2345.com/", "https://123.sogou.com/",
	// software / resource blogs and indexes
	"https://www.appinn.com/", "https://www.iplaysoft.com/", "https://www.ghxi.com/", "https://www.ahhhhfs.com/",
	"https://488.run/", "https://www.dygang.tv/", "https://www.xb6v.com/",
	"https://www.haitunsou.com/", "https://www.melost.cn/", "https://miosou.cc/", "https://www.yunso.net/",
	"https://www.pansearch.me/", "https://sopanya.com/", "https://www.leso.cc/", "https://www.misoso.cc/",
	"https://1.star2.cn/", "http://www.1lou.me/", "https://xykmovie.com/", "https://www.zxzjhd.com/", "https://ddys.io/",
	"https://susuifa.com/", "https://www.5266ys.net/", "https://www.btbtlb.com/", "https://www.acgndog.com/",
	"https://dyyjpro.com/", "https://www.gying.net/", "https://www.hdmoli.pro/", "https://www.kpkuang.fun/",
	"https://www.libvio.mov/", "https://xzys.fun/", "http://www.mihdr.top/", "https://tv.yydsys.top/", "http://kkv.q-23.cn/",
}

// InternationalSeeds are starting points outside mainland China, used when 国际资源 is enabled
// (for servers that can reach them, e.g. in Hong Kong): link directories and well-known places
// that publish torrents/magnets or download links legitimately (open-source software, Linux
// distributions, public-domain books and media, research datasets). The crawler follows their
// links to further sites like any other seed.
var InternationalSeeds = []string{
	// link directories
	"https://curlie.org/", "https://www.dmoz-odp.org/", "https://alternativeto.net/",
	// open-source and Linux distributions (torrent/magnet downloads)
	"https://distrowatch.com/", "https://linuxtracker.org/", "https://www.fosshub.com/", "https://sourceforge.net/",
	"https://ubuntu.com/download/alternative-downloads", "https://www.debian.org/CD/torrent-cd/", "https://archlinux.org/download/",
	// public-domain and openly licensed media, books and datasets
	"https://archive.org/", "https://www.gutenberg.org/", "https://academictorrents.com/", "https://www.legittorrents.info/",
	"https://webtorrent.io/free-torrents", "https://www.publicdomaintorrents.info/", "https://commons.wikimedia.org/",
	// community indexes of file shares
	"https://www.reddit.com/r/opendirectories/", "https://news.ycombinator.com/",
}
