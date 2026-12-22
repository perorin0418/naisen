"""FEAT-0003-LIMIT 相手にできることを限る

AC-0003-12（Windows でのコマンド名の比べ方）は、部品の Go のテストで確かめるので、ここには無い。
"""

import os
import re
import shutil
import socket
import time

from common import eq, has, ok, read, show, write
from calls.lib import Phone, call, listen, naisen, path, serve

ANYTHING = '何でも（run・send・get・ls・forward）'


def start(*args):
    """作業ディレクトリ srv で --auto の内線を起動する"""
    line = listen('--auto', *args, cwd=path('srv'))
    line.number = re.search(r'番号は (\d+)', line.screen)[1]
    return line


def stop(line, caller):
    naisen('hangup', sock='c1')
    caller.exit_code()
    line.signal(2)
    line.exit_code()


def pong(conn):
    conn.sendall(b'pong')
    conn.close()


def forward():
    """naisen forward で相手側の 9100 につなぎ、(届いたデータ, 頼む側の画面) を返す"""
    phone = Phone('forward', '9200', '9100', sock='c1')
    phone.wait('転送しています')
    conn = socket.create_connection(('127.0.0.1', 9200))
    conn.settimeout(3)
    try:
        data = conn.recv(10)
    except OSError as e:
        data = repr(e)
    time.sleep(0.2)
    phone.signal(9)
    phone.exit_code()
    return data, phone.screen


def ask_all():
    """run・send・get・ls・forward を 1 回ずつ頼む"""
    write(path('cli') + '/s.txt', 'S')
    write(path('srv') + '/g.txt', 'G')
    results = {}
    for args in (['run', 'echo', 'ok'], ['send', 's.txt'], ['get', 'g.txt'], ['ls']):
        results[args[0]] = naisen(*args, sock='c1', cwd=path('cli'))
    results['forward'] = forward()
    return results


def codes(results):
    return {k: results[k].code for k in ('run', 'send', 'get', 'ls')}


def run(*args):
    return naisen('run', *args, sock='c1')


def allowed(sock):
    """naisen status の、できることの行"""
    r = naisen('status', sock=sock)
    eq('naisen status の終了コード', r.code, 0)
    return r.out


def refused(item, r):
    """run が 126 で断られ、何も実行されていない"""
    eq(f'{item} の（終了コード, 標準出力）', (r.code, r.out), (126, ''))


def ac_0003_01():
    serve(9100, pong)
    for args in ([], ['--allow', '']):
        shutil.rmtree(path('cli'))
        shutil.rmtree(path('srv'))
        line = start(*args)
        caller = call(line.number)
        r = ask_all()
        eq(f'終了コード（{args}）', codes(r), {'run': 0, 'send': 0, 'get': 0, 'ls': 0})
        eq(f'forward で届いたデータ（{args}）', r['forward'][0], b'pong')
        eq('相手側の s.txt', read(path('srv') + '/s.txt'), b'S')
        eq('こちら側の g.txt', read(path('cli') + '/g.txt'), b'G')
        stop(line, caller)


def ac_0003_02():
    serve(9100, pong)
    start('--allow', ' RUN , get')
    call('1')
    r = ask_all()
    eq('run の終了コード', r['run'].code, 0)
    eq('get の終了コード', r['get'].code, 0)
    eq('send の終了コード', r['send'].code, 1)
    has('send の標準エラー出力', r['send'].err, '相手は send を許していません')
    has('forward の画面', r['forward'][1], '相手は forward を許していません')
    eq('相手側に s.txt がある', os.path.exists(path('srv') + '/s.txt'), False)


def ac_0003_03():
    serve(9100, pong)
    start('--allow', 'none')
    call('1')
    r = ask_all()
    eq('終了コード', codes(r), {'run': 126, 'send': 1, 'get': 1, 'ls': 1})
    for kind in ('run', 'send', 'get', 'ls'):
        has(f'{kind} の標準エラー出力', r[kind].err, f'相手は {kind} を許していません')
    has('forward の画面', r['forward'][1], '相手は forward を許していません')
    eq('相手側に s.txt がある', os.path.exists(path('srv') + '/s.txt'), False)
    eq('こちら側に g.txt がある', os.path.exists(path('cli') + '/g.txt'), False)


def ac_0003_04():
    hits = []
    serve(9100, hits.append)
    line = start('--allow', 'none')
    call('1')
    run('touch', 'x')
    forward()
    naisen('ls', sock='c1')
    time.sleep(0.2)
    has('受ける側の画面', line.screen, '← 相手の依頼を断りました: ')
    eq('断った知らせの回数', line.screen.count('← 相手の依頼を断りました: '), 3)
    eq('touch x が実行された', os.path.exists(path('srv') + '/x'), False)
    eq('宛先に来た接続の数', len(hits), 0)


def ac_0003_05():
    start()
    caller = call('--allow-cmd', 'echo ok', '1', cwd=path('cli'))
    limits = 'run（echo ok だけ）、send、get、ls、forward\n'
    has('発信の起動時の画面', caller.screen, '相手がこちらでできること: ' + limits)
    eq('「かけています」より前に出ている',
       caller.screen.index('相手がこちらでできること: ') < caller.screen.index('かけています'), True)
    r = naisen('run', 'echo', 'ok')
    eq('着信側の run echo ok の（終了コード, 標準出力）', (r.code, r.out), (0, 'ok\n'))
    refused('着信側の run id', naisen('run', 'id'))
    has('着信側の status', allowed('s1'), 'こちらが相手でできること: ' + limits)
    has('発信側の status', allowed('c1'), '相手がこちらでできること: ' + limits)


def ac_0003_06():
    for kind in ('send', 'get', 'ls', 'run'):
        line = start('--allow', kind)
        write(path('srv') + '/g')
        caller = call(line.number)
        r = naisen('ls', sock='c1')
        if kind == 'run':
            eq(f'--allow {kind} の終了コード', r.code, 1)
            has(f'--allow {kind} の標準エラー出力', r.err, '相手は ls を許していません')
        else:
            eq(f'--allow {kind} の終了コード', r.code, 0)
            ok(f'--allow {kind} の一覧', r.out, ' g\n' in r.out)
        stop(line, caller)


def ac_0003_07():
    start('--allow-cmd', 'echo ok')
    call('1')
    r = run('echo', 'ok', '1')
    eq('echo ok 1 の（終了コード, 標準出力）', (r.code, r.out), (0, 'ok 1\n'))
    for args in (['echo', 'ng'], ['/bin/echo', 'ok']):
        r = run(*args)
        refused(' '.join(args), r)
        has(f'{" ".join(args)} の標準エラー出力', r.err, '相手は、このコマンドを許していません')


def ac_0003_08():
    line = start('--allow-cmd', 'echo')
    call('1')
    for tail in ('; id', '| cat', '> f', '< f', '(id)', '$HOME', '`id`', '&', '\n', '\r', '\nid', '\rid'):
        refused(f'echo {tail!r}', run('echo ' + tail))
    eq('f ができた', os.path.exists(path('srv') + '/f'), False)
    eq('受ける側の画面に「相手が実行」がある', '相手が実行' in line.screen, False)


def ac_0003_09():
    start('--allow-cmd', 'echo')
    call('1')
    eq('標準出力', run('echo \'a;b\' "c d" * ~ #x').out, 'a;b c d * ~ #x\n')


def ac_0003_10():
    start('--allow-cmd', 'echo')
    call('1')
    for command in ("echo 'a", 'echo "a', 'echo a\\', 'echo "$HOME"', 'echo "`id`"', '  '):
        r = run(command)
        refused(repr(command), r)
    has('空白だけのときの標準エラー出力', r.err, 'コマンドが空です')


def ac_0003_11():
    start('--allow-cmd', 'echo')
    call('1')
    for command, want in (('echo "\\$HOME"', '$HOME\n'), ('echo \\; \\|', '; |\n')):
        r = run(command)
        eq(f'{command} の（終了コード, 標準出力）', (r.code, r.out), (0, want))


def ac_0003_13():
    start('--allow-cmd', 'echo')
    call('1')
    write(path('cwd') + '/a')
    eq('send の終了コード', naisen('send', 'a', sock='c1').code, 0)
    eq('相手側に a がある', os.path.exists(path('srv') + '/a'), True)
    refused('run true', run('true'))


def ac_0003_14():
    start('--allow', '', '--allow-cmd', 'make')
    call('1')
    refused('run true', run('true'))
    write(path('cwd') + '/a.txt', 'A')
    eq('send の終了コード', naisen('send', 'a.txt', sock='c1').code, 0)
    eq('相手側の a.txt', read(path('srv') + '/a.txt'), b'A')


def ac_0003_15():
    for args in (['--allow', 'write'], ['--allow', 'run,,get'], ['--allow', 'none,run'],
                 ['--allow-cmd', ''], ['--allow-cmd', 'a;b'], ['--allow', 'get', '--allow-cmd', 'ls']):
        for name, command in (('--auto', ['--auto', *args]), ('call 1', ['call', *args, '1'])):
            r = naisen(*command)
            ok(f'{name} {args} の（終了コード, 標準エラー出力の 1 行目）', (r.code, r.err.split('\n')[0][:60]),
               r.code == 2 and '--allow' in r.err)


def ac_0003_16():
    line = start('--allow', 'run,get', '--allow-cmd', 'git status', '--allow-cmd', 'make')
    has('待ち受けの起動時の画面', line.screen, '相手がこちらでできること: run（git status・make だけ）、get\n')
    has('発信側の通話の開始時の画面', call('1').screen, 'こちらが相手でできること: run（git status・make だけ）、get\n')


def ac_0003_17():
    start('--allow-cmd', 'make')
    call('1')
    has('naisen status', allowed('c1'), 'こちらが相手でできること: run（make だけ）、send、get、ls、forward\n')


def ac_0003_18():
    start('--allow', 'send')
    call('1')
    has('naisen status', allowed('c1'), 'こちらが相手でできること: send\n')


def ac_0003_19():
    line = start('--allow', 'none')
    caller = call('1')
    has('naisen status（--allow none）', allowed('c1'), 'こちらが相手でできること: なし\n')
    stop(line, caller)
    line = start()
    caller = call('1')
    has('naisen status（限っていない）', allowed('c1'), f'こちらが相手でできること: {ANYTHING}\n')
    eq('限っていない通話の開始時の画面に「できること」がある', 'できること' in line.screen + caller.screen, False)


def ac_0003_20():
    limited = listen('--allow', 'get', tty=True)
    free = listen(tty=True)
    for line, number, want in ((limited, '1', '次のことができます: get\r\n'),
                               (free, '2', 'コマンドを実行し、ファイルを読み書きできます')):
        Phone('call', '--allow', 'run', number, sock='c' + number)
        line.wait('受けますか')
        has(f'番号 {number} の確かめの画面', line.screen, want, 'こちらが相手でできること: run\r\n')


def ac_0003_21():
    line = start()
    call('--allow', 'get', '1')
    has('着信側の通話の開始時の画面', line.wait('こちらが相手でできること: get\n'), 'こちらが相手でできること: get\n')
    r = naisen('run', 'true')
    eq('着信側の run の終了コード', r.code, 126)
    has('着信側の run の標準エラー出力', r.err, '相手は run を許していません')


def ac_0003_22():
    line = listen(tty=True)
    Phone('call', '1', sock='c1')
    line.wait('受けますか？ [y/N]: ')
    has('着信の確かめの画面', line.screen, '確認コード: ')
    eq('「こちらが相手でできること」がある', 'こちらが相手でできること' in line.screen, False)
