"""FEAT-0001-CALL 通話を始める・終える

AC-0001-13（確認コードの部品に乱数を渡す）は、部品の Go のテストで確かめるので、ここには無い。
"""

import os
import re
import socket
import time

from common import ROOT, Skip, eq, has, hello, ok, read_frame, show, write
from calls.lib import HOST, ME, FakePhone, Phone, call, digits, listen, listening, naisen, path, send, serve

ASK = '受けますか？ [y/N]: '
WAITING = '着信を待っています'
CONNECTED = '通話を始めました'


def ring(call_env=None, call_tty=False):
    """端末で待つ内線に電話をかけ、着信の確かめの画面を出す"""
    line = listen(tty=True)
    caller = Phone('call', '1', sock='c1', cwd=path('caller'), env=call_env, tty=call_tty)
    line.wait(ASK)
    caller.wait('確認コード')
    return line, caller


def ring_again(line):
    """待ち受けに戻っている内線に、もう一度かける"""
    mark = line.mark()
    caller = Phone('call', '1', sock='c1')
    line.wait(ASK, mark=mark)
    return caller


def number_of(line):
    return re.search(r'あなたの番号は (\d+) です', line.screen)[1]


def no_container():
    """コンテナの目印のうち /.dockerenv は隠せない"""
    if os.path.exists('/.dockerenv'):
        raise Skip('/.dockerenv があり、コンテナの中でない状態を作れない')


def unresolvable(*hosts):
    for host in hosts:
        try:
            address = socket.gethostbyname(host)
        except OSError:
            continue
        raise AssertionError(f'{host} が {address} に解決できてしまう')


def ac_0001_01():
    line = listen('--number', '40', '--auto')
    has('標準エラー出力', line.screen, 'あなたの番号は 40 です')
    eq('標準出力', line.out, b'')
    eq('TCP の 7690 で待つアドレス', listening(7690), ['127.0.0.1'])


def ac_0001_02():
    first = listen('--auto')
    second = listen('--auto')
    eq('1 つ目の番号', number_of(first), '1')
    eq('2 つ目の番号', number_of(second), '2')


def ac_0001_03():
    listen('--number', '40', '--auto')
    for sock, where in (('s1', '同じソケットの置き場'), ('s2', '別のソケットの置き場')):
        r = naisen('--number', '40', '--auto', sock=sock)
        eq(f'終了コード（{where}）', r.code, 1)
        has(f'標準エラー出力（{where}）', r.err, '番号 40（ポート 7690）で待ち受けられません: ')


def ac_0001_04():
    for number in ('50', '-1'):
        for more in ([], ['--auto']):
            r = naisen('--number', number, *more)
            eq('終了コード（' + ' '.join(['--number', number, *more]) + '）', r.code, 2)


def ac_0001_05():
    other = socket.create_server(('127.0.0.1', 7651))
    line = listen('--number', '0', '--auto')
    eq('番号', number_of(line), '2')
    other.close()


def ac_0001_06():
    no_container()
    listen('--auto')
    eq('待ち受けるアドレス', listening(7651), ['127.0.0.1'])


def ac_0001_07():
    line = listen('--auto', env={'container': 'podman'})
    has('起動の知らせ', line.screen, '0.0.0.0:', '-p 127.0.0.1:7651:7651')
    for host in ('127.0.0.1', '127.0.0.7'):
        socket.create_connection((host, 7651), 2).close()
        show(f'{host} から', 'つながった')


def ac_0001_08():
    listen(tty=True, env={'container': 'podman'})
    eq('待ち受けるアドレス', listening(7651), ['127.0.0.1'])


def ac_0001_09():
    no_container()
    for args, want in (([], '127.0.0.2'), (['--bind', '127.0.0.3'], '127.0.0.3'), (['--bind', ''], '127.0.0.1')):
        line = listen(*args, '--auto', env={'NAISEN_BIND': '127.0.0.2'})
        eq(f'待ち受けるアドレス（{args}）', listening(7651), [want])
        line.signal(2)
        line.exit_code()


def ac_0001_10():
    # 待ち受けを番号 5、発信側を番号 1 にして、番号の取り違えを見分ける
    line = listen('--number', '5', tty=True)
    caller = Phone('call', '5', sock='c1', cwd=path('caller'))
    line.wait(ASK)
    caller.wait('確認コード')
    theirs = digits(caller.screen, '確認コード ')
    mine = digits(line.screen, '確認コード: ')
    eq('着信側の確認コードが発信側と同じ', mine == theirs, True)
    ok('確認コード', mine, re.fullmatch(r'[0-9]{4}', mine))
    has('着信側の画面', line.screen, f'着信: {ME}@{HOST}（番号 1、linux）', '作業ディレクトリ: ' + path('caller'))


def ac_0001_11():
    line, caller = ring(call_env={'KOYA_PROFILE': 'dev'})
    has('着信側の画面（dev）', line.screen, 'koya プロファイル dev')
    mark = line.mark()
    line.type('n\n')
    caller.exit_code()
    line.wait(WAITING, mark=mark)
    mark = line.mark()
    Phone('call', '1', sock='c1', env={'KOYA_PROFILE': ''})
    screen = line.wait(ASK, mark=mark)
    eq('着信側の画面に koya の行がある（空）', 'koya プロ' in screen, False)


def ac_0001_12():
    line = listen(tty=True)
    codes = []
    for _ in range(5):
        mark = line.mark()
        caller = ring_again(line)
        codes.append(digits(line.since(mark), '確認コード: '))
        line.type('n\n')
        caller.exit_code()
        line.wait(WAITING, mark=mark)
    ok('5 回の確認コード', codes, all(re.fullmatch(r'[0-9]{4}', c) for c in codes) and len(set(codes)) > 1)


def ac_0001_14():
    line, caller = ring()
    mark = line.mark()
    line.type(' YES \n')
    peer = f'番号 1 と{CONNECTED}（相手: {ME}@{HOST}、作業ディレクトリ '
    has('着信側の画面', line.wait('相手: ', mark=mark), peer + path('caller') + '）')
    has('発信側の画面', caller.wait('相手: '), peer + path('cwd') + '）')


def ac_0001_15():
    line = listen(tty=True)
    for name, keys in (('n', b'n\n'), ('空行', b'\n'), ('Ctrl-C', b'\x03')):
        mark = line.mark()
        caller = ring_again(line)
        line.type(keys)
        eq(f'発信側の終了コード（{name}）', caller.exit_code(), 1)
        has(f'発信側の画面（{name}）', caller.screen, '受けてもらえませんでした')
        has(f'着信側の画面（{name}）', line.wait(WAITING, mark=mark), WAITING)
    ring_again(line)


def ac_0001_16():
    line, caller = ring()
    line.type('たぶん\n')
    has('「たぶん」の後の画面', line.wait('y か n で答えてください'), 'y か n で答えてください')
    eq('y の前に通話が始まっている', CONNECTED in line.screen, False)
    line.type('y\n')
    has('y の後の着信側の画面', line.wait(CONNECTED), CONNECTED)
    has('y の後の発信側の画面', caller.wait(CONNECTED), CONNECTED)


def ac_0001_17():
    line, caller = ring(call_tty=True)
    mark = line.mark()
    caller.type(b'\x03')
    eq('発信側の終了コード', caller.exit_code(), 1)
    line.wait('相手が切りました', mark=mark)
    has('着信側の画面', line.wait(WAITING, mark=mark), '相手が切りました', WAITING)


def ac_0001_18():
    r = naisen()
    show('標準エラー出力', r.err)
    eq('終了コード', r.code, 2)


def ac_0001_19():
    line, caller = ring()
    line.type(b'\x04')
    eq('発信側の終了コード', caller.exit_code(), 1)
    has('発信側の画面', caller.screen, '受けてもらえませんでした')
    eq('着信側の終了コード', line.exit_code(), 0)


def ac_0001_20():
    line = listen('--auto', '--number', '40')
    has('起動の知らせ', line.screen, '確かめずに受けます')
    call('40', cwd=path('caller'))
    line.wait(CONNECTED)
    has('受けたときの画面', line.screen,
        f'自動で着信を受けました: {ME}@{HOST}（番号 1、作業ディレクトリ {path("caller")}）', CONNECTED)


def ac_0001_21():
    listen('--auto')
    call('1')
    r = naisen('call', '1', sock='c2')
    has('別の発信の標準エラー出力', r.err, '話し中です')
    eq('別の発信の終了コード', r.code, 1)
    r = naisen('run', 'echo', 'ok', sock='c1')
    eq('元の通話の naisen run の（終了コード, 標準出力）', (r.code, r.out), (0, 'ok\n'))


def ac_0001_22():
    listen('--auto')
    call('1')
    eq('返った枠', send(1, hello(2)), {'t': 'reject', 'msg': '話し中です'})


def ac_0001_23():
    line, caller = ring()
    mark = line.mark()
    for version in (3, 2):
        eq(f'返った枠（版 {version}）', send(1, hello(version)), {'t': 'reject', 'msg': '話し中です'})
    time.sleep(0.3)
    eq('断った後に着信側の画面に増えたもの', line.since(mark), '')
    line.type('y\n')
    has('y の後の着信側の画面', line.wait(CONNECTED), CONNECTED)
    has('y の後の発信側の画面', caller.wait(CONNECTED), CONNECTED)


def ac_0001_24():
    listen('--auto')
    r = send(1, hello(2))
    eq('返った枠の種類', r['t'], 'reject')
    has('理由', r['msg'], '通信の版が違います', '相手 3', '発信側 2')


def ac_0001_25():
    FakePhone(1, version=2)
    has('発信側の画面', call('1').screen, CONNECTED)


def ac_0001_26():
    line = listen('--auto')
    mark = line.mark()
    r = naisen('call', '1@127.0.0.9')
    show('標準エラー出力', r.err)
    eq('終了コード', r.code, 1)
    time.sleep(0.2)
    eq('127.0.0.1 の内線の画面に増えたもの', line.since(mark), '')


def ac_0001_27():
    line = listen('--auto')
    mark = line.mark()
    env = {'NAISEN_HOST': '127.0.0.9'}
    eq('naisen call 1 の終了コード', naisen('call', '1', sock='c1', env=env).code, 1)
    time.sleep(0.2)
    eq('naisen call 1 で内線の画面に増えたもの', line.since(mark), '')
    call('1@127.0.0.1', env=env)
    has('naisen call 1@127.0.0.1 での内線の画面', line.wait('自動で着信'), '自動で着信')


def ac_0001_28():
    unresolvable('host.containers.internal', 'host.docker.internal')
    line = listen('--auto')
    call('1', env={'container': 'podman'})
    has('127.0.0.1 の内線の画面', line.wait('自動で着信'), '自動で着信')


def ac_0001_29():
    # /etc/hosts は、作業場所の hosts を重ねたもの（run.py）
    write(ROOT + '/hosts', '127.0.0.1 localhost\n127.0.0.2 host.containers.internal\n')
    eq('host.containers.internal', socket.gethostbyname('host.containers.internal'), '127.0.0.2')
    unresolvable('host.docker.internal')
    listen('--auto', '--number', '40', '--bind', '127.0.0.2', sock='s2')
    line = listen('--auto', '--number', '40', '--bind', '127.0.0.1', sock='s1')
    call('40@127.0.0.2', sock='c1')
    mark = line.mark()
    r = naisen('call', '40', sock='c2', env={'container': 'podman'})
    has('標準エラー出力', r.err, '話し中です')
    eq('終了コード', r.code, 1)
    time.sleep(0.3)
    eq('127.0.0.1 の内線の画面に増えたもの', line.since(mark), '')
    # 127.0.0.1 の内線が空いていることの確かめ（直接ならかかる）
    call('40@127.0.0.1', sock='c3')
    line.wait('自動で着信')


def ac_0001_30():
    busy = listen('--auto')
    call('1')
    free = listen('--auto')
    call(sock='c2')
    has('空いている内線の画面', free.wait('自動で着信'), '自動で着信')
    eq('通話中だった内線への着信の回数', busy.screen.count('自動で着信'), 1)


def ac_0001_31():
    lines = [listen('--auto'), listen('--auto')]
    r = naisen('call', sock='c1')
    has('電話帳', r.err, 'かけ方', '1@127.0.0.1', '2@127.0.0.1')
    eq('終了コード', r.code, 1)
    time.sleep(0.2)
    eq('着信の回数', [line.screen.count('自動で着信') for line in lines], [0, 0])


def ac_0001_32():
    r = naisen('call')
    has('標準エラー出力', r.err, '見つかりません')
    eq('終了コード', r.code, 1)


def ac_0001_33():
    FakePhone(1, version=2)
    line = listen('--auto')
    eq('版 3 の内線の番号', number_of(line), '2')
    call(sock='c1')
    has('版 3 の内線の画面', line.wait('自動で着信'), '自動で着信')


def ac_0001_34():
    line = listen('--auto')
    call('1')
    r = naisen('call', sock='c2')
    has('電話帳', r.err, 'かけ方', '1@127.0.0.1')
    eq('終了コード', r.code, 1)
    time.sleep(0.2)
    eq('着信の回数（元の通話の 1 回だけ）', line.screen.count('自動で着信'), 1)


def ac_0001_35():
    line = listen('--auto')
    caller = call('1')
    mark = line.mark()
    # naisen hangup の終了コードは見ない（電話のプロセスが返事より先に終わることがある）
    naisen('hangup', sock='c1')
    eq('発信側の終了コード', caller.exit_code(), 0)
    has('発信側の画面', caller.screen, 'naisen: 電話を切りました')
    line.wait('相手が電話を切りました', mark=mark)
    has('着信側の画面', line.wait(WAITING, mark=mark), '相手が電話を切りました')
    has('もう一度かけた発信側の画面', call('1').screen, CONNECTED)


def ac_0001_36():
    line = listen('--auto')
    caller = call('1')
    mark = line.mark()
    caller.signal(9)
    line.wait('通話が切れました', mark=mark)
    has('着信側の画面', line.wait(WAITING, mark=mark), '通話が切れました')
    has('もう一度かけた発信側の画面', call('1').screen, CONNECTED)


def ac_0001_37():
    line = listen('--auto', '--once')
    eq('版 2 の発信への枠の種類', send(1, hello(2))['t'], 'reject')
    line.wait(WAITING)
    time.sleep(0.2)
    eq('断った後も動いている', line.running(), True)
    call('1')
    naisen('hangup', sock='c1')
    eq('通話が終わった後の終了コード', line.exit_code(), 0)


def ac_0001_38():
    for name, number in (('SIGINT', 2), ('SIGTERM', 15)):
        line = listen('--auto')
        line.signal(number)
        eq(f'終了コード（{name}）', line.exit_code(), 0)


def ac_0001_39():
    line = listen('--auto')
    caller = call('1')
    mark = line.mark()
    line.signal(2)
    show('発信側の終了コード', caller.exit_code())
    show('着信側の画面', line.wait(WAITING, mark=mark))
    has('もう一度かけた発信側の画面', call('1').screen, CONNECTED)
    eq('内線が動いている', line.running(), True)


def ac_0001_40():
    line = listen('--auto', tty=True)
    caller = call('1')
    line.wait('naisen(1)> ')
    line.type(b'\x04')
    eq('内線の終了コード', line.exit_code(), 0)
    eq('発信側の終了コード', caller.exit_code(), 0)
    has('発信側の画面', caller.screen, '相手が電話を切りました')


def ac_0001_41():
    line = listen('--auto')
    mark = line.mark()
    for header in ({'t': 'open', 'op': 'run', 'cmd': 'id'}, {'t': 'xxx'}, {'t': 'hello'}):
        eq(f'返った枠（{header}）', send(1, header), None)
    time.sleep(0.3)
    eq('内線の画面に増えたもの', line.since(mark), '')


def ac_0001_42():
    line = listen('--auto')
    mark = line.mark()
    conn = socket.create_connection(('127.0.0.1', 7651))
    conn.settimeout(20)
    start = time.time()
    data = conn.recv(1)
    seconds = round(time.time() - start, 2)
    eq('届いたデータ', data, b'')
    ok('切れるまでの秒数', seconds, 9 < seconds <= 15)
    eq('内線の画面に増えたもの', line.since(mark), '')
    call('1')
    has('次の発信での内線の画面', line.wait('自動で着信'), '自動で着信')


def ac_0001_43():
    listen('--number', '40', '--auto')
    call('40', sock='s1')
    has('naisen status', naisen('status').out, '番号 1: 通話中')
    eq('naisen run --line 1 true の終了コード', naisen('run', '--line', '1', 'true').code, 0)
    with open('/proc/net/tcp6') as f:
        on_ipv6 = [x for x in f if ':1DE3 ' in x and ' 0A ' in x]  # 0x1DE3 は 7651
    eq('7651 で待つもの', listening(7651) + on_ipv6, [])
    try:
        socket.create_connection(('127.0.0.1', 7651), 2)
        raise AssertionError('7651 につながる')
    except ConnectionRefusedError:
        pass
    eq('続けて起動した内線の番号', number_of(listen('--auto')), '2')


def ac_0001_44():
    FakePhone(41, number=5)
    caller = call('41@127.0.0.1')
    has('発信側の画面', caller.screen, '番号 41 と通話を始めました')
    status = naisen('status', sock='c1').out
    has('naisen status', status, '（番号 41、')
    eq('どこかに「番号 5」が出ている', '番号 5' in caller.screen + status, False)


def ac_0001_45():
    FakePhone(41, answer={'t': 'info', 'hello': hello()['hello']})
    r = naisen('call', '41@127.0.0.1')
    has('標準エラー出力', r.err, '相手が naisen ではないようです')
    eq('終了コード', r.code, 1)


def ac_0001_46():
    def read_and_close(conn):
        read_frame(conn)
        conn.close()
    for name, handler in (('読まずに閉じる', socket.socket.close), ('読んでから閉じる', read_and_close)):
        server = serve(7691, handler)
        r = naisen('call', '41@127.0.0.1')
        # accept で待っているスレッドを起こしてから閉じる（閉じるだけでは、待ち受けが残る）
        server.shutdown(socket.SHUT_RDWR)
        server.close()
        has(f'標準エラー出力（{name}）', r.err, '相手の返事を受け取れません: ')
        eq(f'終了コード（{name}）', r.code, 1)


def ac_0001_47():
    line = listen(tty=True)
    for keys in ('\n', 'abc\n'):
        mark = line.mark()
        line.type(keys)
        has(f'{keys!r} の後の画面', line.wait(WAITING, mark=mark), WAITING)
