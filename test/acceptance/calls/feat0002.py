"""FEAT-0002-DIRECTORY 電話帳で内線を探す"""

import json
import re
import socket
import threading
import time

from common import eq, has, hello, ok, show
from calls.lib import HOST, ME, FakePhone, Phone, call, listen, naisen, path, send

ELSEWHERE = {'NAISEN_HOST': '127.0.0.9'}


def probe(version=2):
    return hello(version, probe=True)


def rows(r):
    """一覧の、内線の行"""
    return [x for x in r.err.splitlines() if re.match(r'  \d+@', x)]


def udp():
    return socket.socket(socket.AF_INET, socket.SOCK_DGRAM)


def ac_0002_01():
    line = listen('--auto')
    mark = line.mark()
    eq('返った枠', send(1, probe()), {'t': 'info', 'hello': {
        'version': 3, 'number': 1, 'auto': True, 'host': HOST, 'user': ME, 'cwd': path('cwd'), 'os': 'linux'}})
    time.sleep(0.2)
    eq('内線の画面に増えたもの（通話が始まらない）', line.since(mark), '')


def ac_0002_02():
    listen('--auto')
    s = udp()
    s.settimeout(1)
    s.sendto(b'{"naisen":"?","version":2}', ('127.0.0.1', 7651))
    answer = json.loads(s.recv(4096))
    eq('「?」への答え', answer, {
        'version': 3, 'number': 1, 'auto': True, 'host': HOST, 'user': ME, 'cwd': path('cwd'), 'os': 'linux'})
    s.sendto(b'{"naisen":"x"}', ('127.0.0.1', 7651))
    try:
        answer = s.recv(4096)
    except TimeoutError:
        answer = None
    eq('「x」への答え', answer, None)


def ac_0002_03():
    line = listen(tty=True)
    show('確かめの前の busy', send(1, probe())['hello'].get('busy'))
    Phone('call', '1', sock='c1')
    line.wait('受けますか？ [y/N]: ')
    eq('確かめの間の busy', send(1, probe())['hello'].get('busy'), True)


def ac_0002_04():
    other = udp()
    other.bind(('127.0.0.1', 7690))
    line = listen('--number', '40', '--auto')
    has('起動の知らせ', line.screen, 'あなたの番号は 40 です')
    eq('TCP の問い合わせに返った番号', send(40, probe())['hello']['number'], 40)
    other.close()


def ac_0002_05():
    listen('--auto', '--allow', 'run', env={'KOYA_PROFILE': 'dev'})
    r = send(1, probe(3))['hello']
    eq('profile', r.get('profile'), 'dev')
    eq('limits', r.get('limits'), {'ops': ['run']})


def ac_0002_06():
    listen(tty=True, cwd=path('w1'))
    listen('--auto', cwd=path('w2'))
    call('2')
    r = naisen('list', '--local', sock='c1')
    table = [x.split() for x in r.err.splitlines()]
    who = f'{ME}@{HOST}'
    eq('見出し', table[0], ['かけ方', '状態', '取り方', '相手', '作業ディレクトリ'])
    eq('1 行目', table[1], ['1@127.0.0.1', '待ち受け中', '手で取る', who, path('w1')])
    eq('2 行目', table[2], ['2@127.0.0.1', '話し中', '自動', who, path('w2')])
    eq('標準出力', r.out, '')
    eq('終了コード', r.code, 0)


def ac_0002_07():
    r = naisen('list', '--local')
    show('標準エラー出力', r.err)
    eq('終了コード', r.code, 1)


def ac_0002_08():
    FakePhone(1, version=2, busy=True)
    r = naisen('list', '--local')
    has('一覧', r.err, '版が違う（2）')
    eq('「話し中」が出ている', '話し中' in r.err, False)


def ac_0002_09():
    listen('--auto')
    plain = naisen('list', '127.0.0.1')
    with_at = naisen('list', '@127.0.0.1')
    has('一覧', plain.err, '1@127.0.0.1')
    eq('終了コード', plain.code, 0)
    eq('2 つが同じ', plain.summary == with_at.summary, True)


def ac_0002_10():
    FakePhone(41, number=5)
    r = naisen('list', '--local')
    has('一覧', r.err, '  41@127.0.0.1')
    eq('番号 5 が出ている', '5@' in r.err, False)


def ac_0002_11():
    for args in ([], ['--bind', '0.0.0.0'], ['--number', '40']):
        line = listen('--auto', *args)
        r = naisen('list')
        ok(f'内線の行（{args}）', rows(r), len(rows(r)) == 1)
        eq(f'終了コード（{args}）', r.code, 0)
        line.signal(2)
        line.exit_code()


def ac_0002_12():
    listen('--auto')
    r = naisen('list', env=ELSEWHERE)
    ok('naisen list の内線の行', rows(r), len(rows(r)) == 1 and '1@127.0.0.1' in r.err)
    eq('naisen list の終了コード', r.code, 0)
    r = naisen('list', '--local', env=ELSEWHERE)
    eq('naisen list --local の終了コード', r.code, 1)


def ac_0002_13():
    asked = set()

    def fake(port, number, times):
        """問い合わせに、番号 number を名乗る同じ答えを times 回返す"""
        s = udp()
        s.bind(('127.0.0.1', port))
        info = dict(version=3, number=number, host=f'h{number}', user='u', cwd='/c', os='linux')

        def loop():
            while True:
                _, sender = s.recvfrom(4096)
                asked.add(port)
                for _ in range(times):
                    s.sendto(json.dumps(info).encode(), sender)
        threading.Thread(target=loop, daemon=True).start()

    fake(7690, 0, 1)
    fake(7691, 5, 2)
    r = naisen('list', env=ELSEWHERE)
    eq('問い合わせが来たポート', sorted(asked), [7690, 7691])
    ok('内線の行', rows(r), len(rows(r)) == 1 and rows(r)[0].startswith('  5@127.0.0.1'))
    eq('番号 0 の内線が出ている', 'h0' in r.err, False)
    eq('終了コード', r.code, 0)
