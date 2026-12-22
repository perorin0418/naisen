"""FEAT-0009-GUI ウィンドウでファイルをやり取りする"""

import http.client
import io
import json
import os
import random
import re
import signal
import threading
import time
import urllib.parse
import zipfile

import common
from common import eq, has, need, ok, show, wait
from work.lib import Pair


class Gui:
    """動かしている naisen gui。URL を標準エラー出力から読み、要求を送る"""

    def __init__(self, side, *args, open_browser=False, **options):
        self.proc = side.popen('gui', *([] if open_browser else ['--no-open']), *args, **options)
        self._lines = []
        threading.Thread(target=self._read, daemon=True).start()
        m = wait(lambda: re.search(r'(http://(127\.0\.0\.1:\d+)/\?t=(\w+))', self.screen), 5, lambda: self.screen)
        self.url, self.host, self.token = m.groups()

    def _read(self):
        for line in self.proc.stderr:
            self._lines.append(line.decode())

    @property
    def screen(self):
        return ''.join(self._lines)

    def request(self, method, path, /, body=None, headers=None, token='query', **query):
        """要求を送り、応答（body に中身を入れたもの）を返す。

        token は合言葉の渡し方。'query' は URL、'header' はヘッダー、None は渡さない、ほかはその値を URL で渡す。
        """
        headers = dict(headers or {})
        if token == 'header':
            headers['X-Naisen-Token'] = self.token
        elif token:
            query['t'] = self.token if token == 'query' else token
        conn = http.client.HTTPConnection(self.host, timeout=20)
        conn.request(method, path + ('?' + urllib.parse.urlencode(query) if query else ''), body, headers)
        response = conn.getresponse()
        response.body = response.read()
        conn.close()
        return response

    def get(self, path, /, **options):
        return self.request('GET', path, **options)

    def post(self, path, /, **options):
        return self.request('POST', path, **options)

    def upload(self, items):
        """(名前, 中身) の並びを /api/upload に送る"""
        body = b''
        for name, data in items:
            field = urllib.parse.quote(name, safe='')
            head = f'--XX\r\nContent-Disposition: form-data; name="f:{field}"; filename="x"\r\n\r\n'
            body += head.encode() + data + b'\r\n'
        return self.post('/api/upload', body=body + b'--XX--\r\n', dir='.',
                         headers={'Content-Type': 'multipart/form-data; boundary=XX'})


def is_page(response):
    return b'<html' in response.body.lower()


def ac_0009_01():
    with Pair() as p:
        gui = Gui(p.a)
        ok('t の長さ', len(gui.token), re.fullmatch('[0-9a-f]{32}', gui.token))
        eq('URL のホスト', gui.host.split(':')[0], '127.0.0.1')
        r = gui.get('/')
        eq('状態', r.status, 200)
        eq('ページが返った', is_page(r), True)
        eq('Cache-Control', r.getheader('Cache-Control'), 'no-store')
        eq('Referrer-Policy', r.getheader('Referrer-Policy'), 'no-referrer')


def ac_0009_02():
    with Pair() as p:
        gui = Gui(p.a)
        evil = {'Host': 'evil.example'}
        for name, r in (('合言葉の無い /api/status', gui.get('/api/status', token=None)),
                        ('違う合言葉の /api/status', gui.get('/api/status', token='0' * 32)),
                        ('Host が evil.example のページ', gui.get('/', headers=evil)),
                        ('Host が evil.example の /api/status', gui.get('/api/status', headers=evil))):
            eq(f'{name}の状態', r.status, 403)


def ac_0009_03():
    with Pair() as p:
        p.b.write('a.txt', 'A')
        gui = Gui(p.a)
        r = gui.get('/api/status', token='header')
        eq('/api/status の（状態, Cache-Control）', (r.status, r.getheader('Cache-Control')), (200, 'no-store'))
        eq('/api/download/a.txt の状態', gui.get('/api/download/a.txt', token='header', path='a.txt').status, 403)


def ac_0009_04():
    with Pair() as p:
        r = Gui(p.a).get('/', token=None)
        eq('状態', r.status, 200)
        eq('ページが返った', is_page(r), True)


def ac_0009_05():
    want = common.read(need('NAISEN_GUI_7C1CC4A'))
    with Pair() as p:
        body = Gui(p.a).get('/').body
        show('gui のページ', body)
        show('7c1cc4a の gui.html', want)
        eq('同じ', body == want, True)


def ac_0009_06():
    with Pair() as p:
        p.a.write('a.txt', 'AAAA', mtime=1700000001)
        p.b.write('b.txt', 'BB', mtime=1700000002)
        for side in (p.a, p.b):
            os.mkdir(side.path('dd'))
        gui = Gui(p.a)
        here = json.loads(gui.get('/api/lls').body)
        there = json.loads(gui.get('/api/ls').body)
        for path, listing, want in (('/api/lls', here, ('a.txt', 4, 1700000001)),
                                    ('/api/ls', there, ('b.txt', 2, 1700000002))):
            folder, file = listing['entries']
            eq(f'{path} のフォルダーの（name, dir, size）', (folder['name'], folder['dir'], folder['size']), ('dd', True, 0))
            eq(f'{path} のファイルの（name, dir, size, mtime）', (file['name'], file['dir'], file['size'], file['mtime']),
               (want[0], False, want[1], want[2]))
        eq('/api/put の状態', gui.post('/api/put', path='a.txt', dir=there['path']).status, 200)
        eq('相手側の a.txt', p.b.read('a.txt'), b'AAAA')
        eq('/api/get の状態', gui.post('/api/get', path='b.txt', dir=here['path']).status, 200)
        eq('こちら側の b.txt', p.a.read('b.txt'), b'BB')


def ac_0009_07():
    with Pair() as p:
        p.a.write('a.txt', 'new')
        p.b.write('a.txt', 'old')
        gui = Gui(p.a)
        r = gui.post('/api/put', path='a.txt', dir='.')
        eq('force なしの（状態, 中身）', (r.status, p.b.read('a.txt')), (502, b'old'))
        ok('force なしの応答', r.body.decode(), 'error' in json.loads(r.body))
        r = gui.post('/api/put', path='a.txt', dir='.', force='1')
        eq('force=1 の（状態, 中身）', (r.status, p.b.read('a.txt')), (200, b'new'))


def ac_0009_08():
    with Pair(connect=False) as p:
        gui = Gui(p.b)
        r = gui.get('/api/status')
        eq('/api/status の（状態, inCall）', (r.status, json.loads(r.body)['inCall']), (200, False))
        eq('/api/ls の状態', gui.get('/api/ls').status, 502)


def ac_0009_09():
    with Pair() as p:
        os.symlink('no', p.a.path('l'))
        r = Gui(p.a).post('/api/put', path='l', dir='.')
        show('応答', r.body.decode())
        eq('状態', r.status, 502)


def ac_0009_10():
    with Pair() as p:
        p.b.write('x.txt', 'old')
        r = Gui(p.a).upload([('x.txt', b'X'), ('y.txt', b'Y'), ('d/z.txt', b'Z')])
        eq('状態', r.status, 200)
        eq('（name, ok）', [(x['name'], x['ok']) for x in json.loads(r.body)],
           [('x.txt', False), ('y.txt', True), ('d', True)])
        eq('相手側の（x.txt, y.txt, d/z.txt）', [p.b.read(n) for n in ('x.txt', 'y.txt', 'd/z.txt')], [b'old', b'Y', b'Z'])


def ac_0009_11():
    with Pair() as p:
        gui = Gui(p.a)
        for name in ('../x', '/x', 'a:b'):
            bad, good = (name, b'1'), ('y.txt', b'Y')
            for order, items in (('先', [bad, good]), ('後', [good, bad])):
                r = gui.upload(items)
                eq(f'{name}（y.txt より{order}）の状態', r.status, 502)
                ok('応答', r.body.decode(), 'error' in json.loads(r.body))
        eq('相手側の中身', os.listdir(p.b.dir), [])


def ac_0009_12():
    with Pair() as p:
        gui = Gui(p.a)
        r = gui.upload([])
        eq('状態', r.status, 502)
        has('応答', r.body.decode(), '空のフォルダーは送れません')
        show('本文の無い要求への応答', gui.post('/api/upload', dir='.').body.decode())


def ac_0009_13():
    with Pair() as p:
        r = Gui(p.a).upload([('a/../b.txt', b'B')])
        eq('状態', r.status, 200)
        eq('相手側の中身', {n: p.b.read(n) for n in os.listdir(p.b.dir)}, {'b.txt': b'B'})


def ac_0009_14():
    with Pair() as p:
        p.b.write('b.txt', 'B')
        p.b.write('d/s/f', 'F')
        os.mkdir(p.b.path('d/e'))
        os.symlink('s/f', p.b.path('d/l'))
        gui = Gui(p.a)
        r = gui.get('/api/download/b.txt', path='b.txt')
        eq('b.txt の（状態, 中身）', (r.status, r.body), (200, b'B'))
        r = gui.get('/api/download/d.zip', path='d')
        has('d の Content-Disposition', r.getheader('Content-Disposition'), 'd.zip')
        z = zipfile.ZipFile(io.BytesIO(r.body))
        eq('zip の項目（リンク l は無い）', sorted(z.namelist()), ['d/', 'd/e/', 'd/s/', 'd/s/f'])
        eq('zip の d/s/f', z.read('d/s/f'), b'F')


def ac_0009_15():
    with Pair() as p:
        p.b.write('index.html', 'SECRET')
        r = Gui(p.a).get('/api/download/index.html', path='index.html')
        eq('状態', r.status, 301)
        show('Location', r.getheader('Location'))
        ok('中身', r.body, b'SECRET' not in r.body)


def ac_0009_16():
    with Pair() as p:
        r = Gui(p.a).get('/api/download/no', path='no')
        show('応答', r.body.decode())
        eq('状態', r.status, 502)


def ac_0009_17():
    # 見回りの間隔のどこで送っても成り立つかを、送る時をずらして 3 回見る
    for _ in range(3):
        with Pair() as p:
            gui = Gui(p.a)
            time.sleep(random.random() * 2)
            start = time.time()
            eq('/api/bye の状態', gui.post('/api/bye').status, 200)
            code = gui.proc.wait(12)
            seconds = round(time.time() - start, 2)
            eq('終了コード', code, 0)
            ok('終わるまでの秒数', seconds, 5 < seconds <= 10)


def ac_0009_18():
    with Pair() as p:
        gui = Gui(p.a)
        gui.post('/api/bye')
        time.sleep(2)
        gui.get('/api/status')
        time.sleep(10)
        eq('10 秒後に動いている', gui.proc.poll() is None, True)


def ac_0009_19():
    with Pair() as p:
        gui = Gui(p.a)
        p.a.phone.send_signal(signal.SIGINT)
        p.a.phone.wait(5)
        time.sleep(8)
        eq('電話が終わって 8 秒後に動いている', gui.proc.poll() is None, True)
        gui.proc.send_signal(signal.SIGINT)
        eq('SIGINT の後の終了コード', gui.proc.wait(5), 0)


def ac_0009_20():
    with Pair() as p:
        gui = Gui(p.a)
        start = time.time()
        gui.post('/api/bye')
        time.sleep(2)
        eq('ページの状態', gui.get('/').status, 200)
        code = gui.proc.wait(12)
        seconds = round(time.time() - start, 2)
        eq('終了コード', code, 0)
        ok('/api/bye から終わるまでの秒数', seconds, seconds <= 10)


def ac_0009_21():
    with Pair(connect=False) as p:
        for args in (['gui', '--no-open'], ['gui', '--line', '33', '--no-open']):
            r = p.a.naisen(*args, timeout=5)
            show(f'naisen {" ".join(args)} の標準エラー出力', r.err)
            eq(f'naisen {" ".join(args)} の終了コード', r.code, 2)


def ac_0009_22():
    with Pair(connect=False) as p:
        r = p.b.naisen('gui', '--dir', 'nodir', '--no-open', timeout=5)
        show('標準エラー出力', r.err)
        eq('終了コード', r.code, 2)


def ac_0009_23():
    with Pair(connect=False) as p:
        gui = Gui(p.b)
        has('標準エラー出力', gui.screen, f'番号 {p.number} の')


def ac_0009_24():
    with Pair() as p:
        waiting = p.b.popen('--auto', '--bind', '127.0.0.1', '--number', '33')
        wait(lambda: os.path.exists(f'{p.b.sock}/33.sock'), 10, '2 つ目の電話の起動')
        status = json.loads(Gui(p.b).get('/api/status').body)
        eq('/api/status の（line, inCall）', (status['line'], status['inCall']), (p.number, True))
        eq('2 つ目の電話が動いている', waiting.poll() is None, True)


def ac_0009_25():
    with Pair(connect=False) as p:
        only = p.dir + '/path'
        called = p.dir + '/args'
        os.mkdir(only)
        common.write(only + '/google-chrome', f'#!/bin/sh\necho "$@" > {called}\n')
        os.chmod(only + '/google-chrome', 0o755)
        env = {**p.b.env, 'PATH': only}

        gui = Gui(p.b, open_browser=True, env={**env, 'DISPLAY': ':99'})
        wait(lambda: os.path.exists(called) and common.read(called).endswith(b'\n'), 5, 'google-chrome の起動')
        args = common.read(called).decode().split()
        ok('google-chrome の最初の引数の始まり', args[0][:23], args[0] == '--app=' + gui.url)
        os.remove(called)

        gui = Gui(p.b, open_browser=True, env=env)
        time.sleep(1)
        eq('DISPLAY が無いときに google-chrome が起動された', os.path.exists(called), False)
        eq('DISPLAY が無いときに URL が出た', gui.url in gui.screen, True)
