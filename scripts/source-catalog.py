"""Rebuild the inert source inventory from the JSON and HTML exports. No network access."""
import argparse
from html.parser import HTMLParser
import json
from pathlib import Path
import re
from urllib.parse import urlsplit


class Directory(HTMLParser):
    def __init__(self):
        super().__init__()
        self.reading = False
        self.data = []

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        self.reading = tag == 'script' and a.get('type') == 'application/json' and a.get('id') == 'data'

    def handle_data(self, text):
        if self.reading:
            self.data.append(text)

    def handle_endtag(self, tag):
        self.reading = False


def convert(sources, directory):
    obj = json.loads(sources.read_text(encoding='utf-8'))
    html = Directory()
    html.feed(directory.read_text(encoding='utf-8'))
    if obj != json.loads(''.join(html.data)) or obj['schema'] != 'LinkRadar.source-catalog/1.0':
        raise ValueError("unexpected schema or exports disagree")
    seen = set()
    lines = []
    for row in obj['records']:
        key, mode = row['id'], row['mode']
        if not re.fullmatch('[A-Za-z0-9._-]{1,100}', key) or key in seen or mode not in set('FBIQPVXO'):
            raise ValueError("invalid record")
        seen.add(key)
        # Never copy arbitrary links, instructions, query parameters or credentials.
        host = (urlsplit(row['homepage']).hostname or '').encode('idna').decode()
        if not re.fullmatch('[A-Za-z0-9.-]*', host):
            raise ValueError("invalid domain")
        ids = {'DataCite': [], 'OpenAlex': []}
        if row.get("providers"):
            for provider in row['providers']:
                value = provider['id']
                if not re.fullmatch('[A-Za-z0-9._-]{1,100}', value):
                    raise ValueError('invalid repository id')
                ids[provider['source']].append(value)
        lines.append('\t'.join([key, mode, host, ','.join(ids['DataCite']) or '-', ','.join(ids['OpenAlex']) or '-']))
    if len(lines) != obj['counts']['records']:
        raise ValueError('incomplete directory')
    return '\n'.join(lines) + '\n'


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('json', type=Path)
    parser.add_argument('html', type=Path)
    args = parser.parse_args()
    output = Path(__file__).resolve().parents[1] / 'internal/metadata/inventory.tsv'
    output.write_text(convert(args.json, args.html), encoding='utf-8')
