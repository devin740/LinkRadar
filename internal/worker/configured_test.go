package worker

import "github.com/devin740/LinkRadar/internal/netsearch"

func configuredFixtures() []netsearch.Engine {
	rows, err := netsearch.ParseSources(`origin	-
publishers	-
swarm	-
hashcsv https://search.example/
gutendex	https://gutendex.com
kiwix	https://opds.library.kiwix.org
modrinth	https://api.modrinth.com
commons	https://commons.wikimedia.org
zenodo	https://zenodo.org
openverse	https://api.openverse.org
librivox	https://librivox.org
arxiv	https://export.arxiv.org
torznab	-
hashquery https://search.example/
hashindex https://search.example/
ubuntu	https://ubuntu.com/download/alternative-downloads
webtorrent	https://webtorrent.io/free-torrents
japan	https://jpsearch.go.jp
releases	https://api.github.com
searxng	-
archive	https://archive.org
hashdetail https://search.example/
hashcards https://search.example/
hashrows https://search.example/
diskjson https://search.example/
sharejson https://search.example/
mediajson https://search.example/ https://api.example
pathcards https://search.example/
threadjson https://search.example/
postcards https://search.example/
modulecards https://search.example/
blogcards https://search.example/
formlist https://search.example/`)
	if err != nil {
		panic(err)
	}
	var out []netsearch.Engine
	for _, r := range rows {
		out = append(out, r.Engine())
	}
	return out
}
