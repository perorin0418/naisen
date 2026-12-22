"""FEAT-0005-FILES ファイルとディレクトリをやり取りする

AC-0005-12・18〜21（tar の展開の部品）は、部品の Go のテストで確かめるので、ここには無い。
"""

import json
import os
import signal
import time

import common
from common import eq, has, ok, show, wait
from work.lib import DATA, Pair

GIB2 = 2 << 30


def tree(root):
    """ディレクトリの下の構成。中身・リンク先も入れ、2 つの場所が同じかを比べられるようにする"""
    found = {}
    for directory, dirs, files in os.walk(root):
        for name in dirs + files:
            p = os.path.join(directory, name)
            rel = os.path.relpath(p, root)
            if os.path.islink(p):
                found[rel] = ('リンク', os.readlink(p))
            elif os.path.isdir(p):
                found[rel] = ('ディレクトリ',)
            else:
                found[rel] = ('ファイル', common.read(p))
    return found


def ac_0005_01():
    with Pair() as p:
        p.a.write('a.txt', 'AAA')
        os.mkdir(p.b.path('dir'))
        for args, placed in ((['a.txt', 'dir'], 'dir/a.txt'), (['a.txt', 'new'], 'new'), (['a.txt'], 'a.txt')):
            r = p.a.naisen('send', *args)
            name = f'naisen send {" ".join(args)}'
            eq(f'{name} の終了コード', r.code, 0)
            has(f'{name} の標準エラー出力', r.err, '1 ファイル', '3 B')
            eq(f'相手側の {placed}', p.b.read(placed), b'AAA')


def ac_0005_02():
    with Pair() as p:
        p.b.write('a.txt', 'AAA')
        elsewhere = p.dir + '/C'
        os.makedirs(elsewhere + '/dir')
        for args in (['a.txt'], ['a.txt', 'b.txt'], ['a.txt', 'dir']):
            eq(f'naisen get {" ".join(args)} の終了コード', p.a.naisen('get', *args, cwd=elsewhere).code, 0)
        content = ('ファイル', b'AAA')
        eq('C の中身', tree(elsewhere),
           {'dir': ('ディレクトリ',), 'a.txt': content, 'b.txt': content, 'dir/a.txt': content})
        eq('電話を起動したディレクトリの中身', os.listdir(p.a.dir), [])


def ac_0005_03():
    with Pair() as p:
        p.a.write('a.txt', 'AAA')
        r = p.a.naisen('send', 'a.txt', 'no/b.txt')
        show('標準エラー出力', r.err)
        eq('終了コード', r.code, 1)
        eq('相手側の中身', os.listdir(p.b.dir), [])


def ac_0005_04():
    with Pair() as p:
        common.write(p.b.home + '/h.txt', 'H')
        eq('終了コード', p.a.naisen('get', '~/h.txt').code, 0)
        eq('受け取った h.txt', p.a.read('h.txt'), b'H')


def ac_0005_05():
    with Pair() as p:
        p.a.write('d/p', 'x' * 1023)
        p.a.write('d/q', 'x' * 1536)
        os.symlink('p', p.a.path('d/l'))
        for name, want in (('d/p', '（1 ファイル、1023 B）'), ('d/q', '（1 ファイル、1.5 KiB）'),
                           ('d', '（2 ファイル、2.5 KiB）')):
            has(f'naisen send {name} の結果', p.a.naisen('send', name).err, want)


def ac_0005_06():
    with Pair() as p:
        p.a.write('tree/x/y/f', 'F')
        os.makedirs(p.a.path('tree/empty'))
        p.a.write('tree/big', DATA)
        os.symlink('no/where', p.a.path('tree/lnk'))
        want = tree(p.a.path('tree'))
        eq('naisen send の終了コード', p.a.naisen('send', 'tree').code, 0)
        show('相手側の構成', sorted((k, v[0]) for k, v in tree(p.b.path('tree')).items()))
        eq('相手側が元と同じ', tree(p.b.path('tree')) == want, True)
        os.mkdir(p.a.path('o'))
        eq('naisen get の終了コード', p.a.naisen('get', 'tree', 'o').code, 0)
        eq('受け取ったものが元と同じ', tree(p.a.path('o/tree')) == want, True)


def ac_0005_07():
    with Pair() as p:
        for name, mode in (('a', 0o751), ('b', 0o444), ('c', 0o4755)):
            p.a.write('d/' + name, 'x', mode)
        eq('元の権限', [p.a.mode('d/' + n) for n in 'abc'], ['0o751', '0o444', '0o4755'])
        eq('終了コード', p.a.naisen('send', 'd').code, 0)
        eq('置かれた権限', [p.b.mode('d/' + n) for n in 'abc'], ['0o751', '0o644', '0o755'])


def ac_0005_08():
    with Pair() as p:
        p.a.write('d/a', 'x')
        os.mkfifo(p.a.path('d/p'))
        eq('終了コード', p.a.naisen('send', 'd').code, 0)
        eq('置かれたもの', os.listdir(p.b.path('d')), ['a'])


def ac_0005_09():
    with Pair() as p:
        p.a.write('a', 'x', mtime=1000000000)
        start = time.time()
        eq('終了コード', p.a.naisen('send', 'a').code, 0)
        mtime = os.stat(p.b.path('a')).st_mtime
        ok('置かれたファイルの更新日時と、送り始めた時刻の差（秒）', round(mtime - start, 2),
           start - 2 < mtime < time.time() + 2)


def ac_0005_10():
    with Pair(umask=0o077) as p:
        p.a.write('m/f', 'x', 0o755)
        os.mkdir(p.a.path('m/d'))
        os.chmod(p.a.path('m/d'), 0o500)
        eq('終了コード', p.a.naisen('send', 'm').code, 0)
        eq('置かれた権限（m/f、m/d、m）', [p.b.mode(x) for x in ('m/f', 'm/d', 'm')], ['0o755', '0o700', '0o700'])


def ac_0005_11():
    with Pair() as p:
        p.a.write('f', 'x')
        os.symlink('f', p.a.path('l'))
        eq('終了コード', p.a.naisen('send', 'l').code, 0)
        eq('相手側の l のリンク先', os.readlink(p.b.path('l')), 'f')


def overwrite(kind, requester, target):
    """-f なしでは断られて中身が変わらず、-f を付けると変わる"""
    r = requester.naisen(kind, 'a.txt')
    eq(f'naisen {kind} の（終了コード, 中身）', (r.code, target.read('a.txt')), (1, b'old'))
    r = requester.naisen(kind, '-f', 'a.txt')
    eq(f'naisen {kind} -f の（終了コード, 中身）', (r.code, target.read('a.txt')), (0, b'new'))


def ac_0005_13():
    with Pair() as p:
        p.a.write('a.txt', 'new')
        p.b.write('a.txt', 'old')
        overwrite('send', p.a, p.b)
        has('受ける側の画面', p.b.screen, '← ファイルを受け取れませんでした: ')
        eq('無いファイルの get の終了コード', p.a.naisen('get', 'nofile').code, 1)
        has('受ける側の画面', p.b.screen, '← ファイルを渡せませんでした: ')


def ac_0005_14():
    with Pair() as p:
        p.b.write('d/x', 'old x')
        p.b.write('d/y', 'old y')
        p.a.write('d/x', 'new x')
        p.a.write('d/z', 'new z')
        os.chmod(p.b.path('d'), 0o700)
        os.chmod(p.b.path('d/x'), 0o600)
        os.chmod(p.a.path('d'), 0o755)
        os.chmod(p.a.path('d/x'), 0o755)
        eq('終了コード', p.a.naisen('send', '-f', 'd').code, 0)
        eq('相手側の d', {k: v[1] for k, v in tree(p.b.path('d')).items()},
           {'x': b'new x', 'y': b'old y', 'z': b'new z'})
        eq('上書きした後の権限（d、d/x）', [p.b.mode(x) for x in ('d', 'd/x')], ['0o700', '0o755'])


def ac_0005_15():
    with Pair() as p:
        p.a.write('a.txt', 'x')
        p.b.write('a.txt/keep', 'k')
        r = p.a.naisen('send', '-f', 'a.txt', '.')
        show('標準エラー出力', r.err)
        eq('終了コード', r.code, 1)
        eq('相手側の a.txt/keep', p.b.read('a.txt/keep'), b'k')


def ac_0005_16():
    with Pair() as p:
        p.a.write('a.txt', 'new')
        p.b.write('o', 'orig')
        os.symlink('o', p.b.path('a.txt'))
        eq('終了コード', p.a.naisen('send', '-f', 'a.txt').code, 0)
        eq('a.txt がリンクのまま', os.path.islink(p.b.path('a.txt')), False)
        eq('（a.txt, o）の中身', (p.b.read('a.txt'), p.b.read('o')), (b'new', b'orig'))


def ac_0005_17():
    with Pair() as p:
        p.a.write('a.txt', 'old')
        p.b.write('a.txt', 'new')
        overwrite('get', p.a, p.a)


def ac_0005_22():
    with Pair() as p:
        p.a.write('a:', 'x')
        for name in ('/', 'nofile', 'a:'):
            r = p.a.naisen('send', name)
            show(f'naisen send {name} の標準エラー出力', r.err)
            eq(f'naisen send {name} の終了コード', r.code, 1)
        eq('相手側の中身', os.listdir(p.b.dir), [])


def ac_0005_23():
    with Pair() as p:
        p.a.write('W/f', 'x')
        eq('終了コード', p.a.naisen('send', '.', cwd=p.a.path('W')).code, 0)
        eq('相手側の中身', tree(p.b.dir), {'W': ('ディレクトリ',), 'W/f': ('ファイル', b'x')})


def ac_0005_24():
    with Pair() as p:
        p.a.sparse('big', GIB2)
        send = p.a.popen('send', 'big')
        wait(lambda: p.b.has('big'), 10, '置き先のファイルができる')
        send.send_signal(signal.SIGINT)
        _, err = send.communicate(timeout=20)
        show('標準エラー出力', err.decode())
        eq('終了コード', send.returncode, 1)
        warning = '途中まで書いたファイルが残っていることがあります'
        wait(lambda: warning in p.b.screen, 5, lambda: p.b.screen)
        has('受ける側の画面', p.b.screen, warning)
        size = os.path.getsize(p.b.path('big'))
        ok('残ったファイルのバイト数', size, size < GIB2)
        os.remove(p.b.path('big'))


def ac_0005_25():
    with Pair() as p:
        p.b.sparse('big', GIB2)
        get = p.a.popen('get', 'big')
        wait(lambda: p.a.has('big'), 10, '受け取るファイルができる')
        get.send_signal(signal.SIGINT)
        _, err = get.communicate(timeout=20)
        show('標準エラー出力', err.decode())
        eq('終了コード', get.returncode, 1)
        size = os.path.getsize(p.a.path('big'))
        ok('残ったファイルのバイト数', size, size < GIB2)
        os.remove(p.a.path('big'))


def ac_0005_26():
    for gap in (0, 0.05):
        with Pair() as p:
            p.a.sparse('big', GIB2)
            send = p.a.popen('send', 'big')
            wait(lambda: p.b.has('big'), 10, '置き先のファイルができる')
            start = time.time()
            send.send_signal(signal.SIGINT)
            time.sleep(gap)
            send.send_signal(signal.SIGINT)
            code = send.wait(20)
            seconds = round(time.time() - start, 2)
            ok(f'終了コード（{gap} 秒空けて 2 回）', code, code in (1, 130))
            ok(f'終わるまでの秒数（{gap} 秒空けて 2 回）', seconds, seconds < 10)
        os.remove(p.b.path('big'))


def place_list(p):
    """一覧の確かめに使うもの: ディレクトリ Zd、12 バイトの b、1 バイトの A、Zd へのリンク l"""
    os.mkdir(p.b.path('Zd'))
    p.b.write('b', 'x' * 12, mtime=1700000000)
    p.b.write('A', 'a', mtime=1700000000)
    os.symlink('Zd', p.b.path('l'))


def ac_0005_27():
    with Pair() as p:
        place_list(p)
        r = p.a.naisen('ls', '--json')
        eq('終了コード', r.code, 0)
        listing = json.loads(r.out)
        entries = {e['name']: e for e in listing['entries']}
        eq('項目', list(listing), ['path', 'parent', 'sep', 'entries'])
        eq('（path, parent, sep）', (listing['path'], listing['parent'], listing['sep']), (p.b.dir, p.dir, '/'))
        eq('entries の順', list(entries), ['l', 'Zd', 'A', 'b'])
        eq('b の（size, mtime）', (entries['b']['size'], entries['b']['mtime']), (12, 1700000000))
        eq('Zd と l の size', (entries['Zd']['size'], entries['l']['size']), (0, 0))
        eq('link があるもの', [n for n, e in entries.items() if 'link' in e], ['l'])
        eq('字下げ 2 の JSON である', r.out == json.dumps(listing, indent=2) + '\n', True)


def ac_0005_28():
    with Pair() as p:
        place_list(p)
        r = p.a.naisen('ls', env={**p.a.env, 'TZ': 'Asia/Tokyo'})
        has('標準エラー出力', r.err, f'相手側 {p.b.dir}:')
        lines = r.out.split('\n')
        ok('ディレクトリの行', lines[:2], lines[0].endswith('   -  l/@') and lines[1].endswith('   -  Zd/'))
        eq('ファイルの行', lines[2:], ['2023-11-15 07:13   1  A', '2023-11-15 07:13  12  b', ''])


def ac_0005_29():
    with Pair() as p:
        os.mkdir(p.b.path('e'))
        p.b.write('f', 'x')
        r = p.a.naisen('ls', '--json', 'e')
        eq('空のディレクトリの（終了コード, entries）', (r.code, json.loads(r.out)['entries']), (0, []))
        for name in ('f', 'none'):
            eq(f'naisen ls {name} の終了コード', p.a.naisen('ls', name).code, 1)


def ac_0005_30():
    with Pair() as p:
        for i in range(9000):
            p.b.write(f'{i:0100d}')
        r = p.a.naisen('ls')
        show('標準エラー出力', r.err)
        ok('終了コード', r.code, r.code != 0)
        wait(lambda: p.a.phone.poll() is not None, 5, '発信側の電話が終わる')
        time.sleep(0.2)
        show('発信側の画面の終わり', p.a.screen[-120:])
        show('着信側の画面の終わり', p.b.screen[-200:])


def ac_0005_31():
    with Pair() as p:
        p.a.write('a', 'x')
        p.a.naisen('send', 'a')
        time.sleep(0.2)
        p.a.naisen('get', 'a', 'c')
        time.sleep(0.2)
        before = p.b.screen
        has('受ける側の画面', before, '← 相手がファイルを送ってきます → ', '← 受け取りました: ',
            '← 相手にファイルを渡します: ', '← 渡しました')
        eq('ls の終了コード', p.a.naisen('ls').code, 0)
        time.sleep(0.3)
        eq('ls で受ける側の画面に増えたもの', p.b.screen[len(before):], '')


def ac_0005_32():
    with Pair(['--allow', 'run']) as p:
        p.b.write('b.txt', 'B')
        p.a.write('a.txt', 'A')
        for args in (['send', 'a.txt'], ['get', 'b.txt'], ['ls']):
            r = p.a.naisen(*args)
            show(f'naisen {" ".join(args)} の標準エラー出力', r.err)
            eq(f'naisen {" ".join(args)} の（終了コード, 標準出力）', (r.code, r.out), (1, ''))
        eq('（こちら側, 相手側）の中身', (os.listdir(p.a.dir), os.listdir(p.b.dir)), (['a.txt'], ['b.txt']))
