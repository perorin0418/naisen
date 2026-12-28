"""FEAT-0007-MULTIPLEX 1 つの通話で同時にいくつも頼む"""

import os
import pty
import re
import signal
import struct
import subprocess
import threading
import time

from common import ROOT, commands, eq, frame, has, need, ok, show, wait
from work.feat0006 import Forward, exchange
from work.lib import BIN, DATA, Pair, Server, Side, Wire

MIB = 1 << 20


def echo_ok(p):
    """同じ向きと逆向きの naisen run echo ok が、どちらも 5 秒以内に通る"""
    for name, side in (('同じ向き', p.a), ('逆向き', p.b)):
        r = side.naisen('run', 'echo', 'ok', timeout=5)
        eq(f'{name}の run echo ok の（終了コード, 標準出力）', (r.code, r.out), (0, 'ok\n'))
        ok(f'{name}の run echo ok の秒数', r.seconds, r.seconds < 5)


def ac_0007_01():
    with Pair() as p:
        stalled = p.a.popen('run', 'head -c 100000000 /dev/zero')
        time.sleep(2)
        echo_ok(p)
        eq('止めている run が動いている', stalled.poll() is None, True)


def ac_0007_02():
    with Pair() as p:
        sleep = p.a.popen('run', 'sleep 30')
        wait(lambda: commands('sleep 30'))
        p.a.write('f', 'x')
        for args in (['run', 'echo', 'ok'], ['send', 'f']):
            r = p.a.naisen(*args, timeout=5)
            eq(f'naisen {" ".join(args)} の終了コード', r.code, 0)
            ok(f'naisen {" ".join(args)} の秒数', r.seconds, r.seconds < 5)
        eq('run sleep 30 が動いている', sleep.poll() is None, True)


def ac_0007_03():
    with Pair() as p:
        with open(p.a.sparse('zero', 100_000_000), 'rb') as f:
            sleep = p.a.popen('run', 'sleep 30', stdin=f)
        wait(lambda: commands('sleep 30'))
        time.sleep(1)
        echo_ok(p)
        eq('run sleep 30 が動いている', sleep.poll() is None, True)


# ---------------------------------------------------------------- 並べ替える前の版（7c1cc4a）との組み合わせ

class Terminal:
    """端末で起動し、着信に y で答える内線（確認コードは、手で取る内線にだけ出る）"""

    def __init__(self, side, *args, binary):
        self._master, slave = pty.openpty()
        self._output = b''
        side.phone = subprocess.Popen([binary, *args], cwd=side.dir, env=side.env, stdin=slave, stdout=slave,
                                      stderr=slave, start_new_session=True)
        os.close(slave)
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self):
        while True:
            try:
                data = os.read(self._master, 65536)
            except OSError:
                return
            if not data:
                return
            self._output += data
            if self._output.endswith('[y/N]: '.encode()):
                os.write(self._master, b'y\n')

    @property
    def screen(self):
        return self._output.decode('utf8', 'replace')


class TerminalPair:
    """端末で起動して y で答える内線 b（版 listener）と、発信側 a（版 caller）"""

    def __init__(self, name, caller, listener, *listen_args):
        base = f'{ROOT}/{name}'
        self.a, self.b = Side(base, 'a'), Side(base, 'b')
        self.line = Terminal(self.b, '--bind', '127.0.0.1', '--number', '33', *listen_args, binary=listener)
        wait(lambda: 'あなたの番号は' in self.line.screen, 10, lambda: self.line.screen)
        self.a.start('call', '33@127.0.0.1', binary=caller)
        wait(lambda: '通話を始めました' in self.a.screen and '通話を始めました' in self.line.screen, 10,
             lambda: self.a.screen + self.line.screen)
        code = re.search(r'確認コード (\d{4})', self.a.screen)[1]
        eq('両側の確認コードが同じ', f'確認コード: {code}' in self.line.screen, True)

    def hang_up(self, binary):
        hang_up(self.a, self.b, binary)
        self.b.phone.kill()
        self.b.phone.wait()


def hang_up(caller, listener, binary):
    """naisen hangup の後、5 秒以内に両側の通話が終わる。

    発信側は電話のプロセスが終わり、着信側は通話していない状態に戻る。
    naisen hangup の終了コードは判定しない（発信側では、電話のプロセスが返事より先に終わることがある）。
    """
    start = time.time()
    show('naisen hangup の終了コード', caller.naisen('hangup', binary=binary).code)
    caller.phone.wait(5)
    wait(lambda: '通話していない' in listener.naisen('status').out, max(0.1, start + 5 - time.time()), '着信側の通話が終わる')
    seconds = round(time.time() - start, 2)
    ok('hangup から両側の通話が終わるまでの秒数', seconds, seconds <= 5)


def cancelled(side, binary):
    """run sleep 60 を Ctrl-C で取り消したときの終了コード。相手側の sleep が止まることも見る"""
    run = side.popen('run', 'sleep 60', binary=binary)
    wait(lambda: commands('sleep 60'))
    run.send_signal(signal.SIGINT)
    code = run.wait(10)
    wait(lambda: not commands('sleep 60'), 3, '相手側の sleep が止まる')
    return code


def every_kind(me, peer, binary):
    """me の側から、版 binary の naisen で、どの種類の仕事も通ることを見る"""
    def naisen(*args, **options):
        return me.naisen(*args, binary=binary, **options)

    same = {}
    me.write('s1', DATA)
    peer.write('g1', DATA[::-1])
    with open(me.path('s1'), 'rb') as f:
        r = naisen('run', 'cat', stdin=f)
    same['run'] = r.code == 0 and r.stdout == DATA
    same['send'] = naisen('send', 's1', 's2').code == 0 and peer.read('s2') == DATA
    same['get'] = naisen('get', 'g1', 'g2').code == 0 and me.read('g2') == DATA[::-1]
    forward = Forward(me, '0', f'127.0.0.1:{Server().port}', binary=binary)
    same['forward'] = exchange(forward.connect(), DATA) == DATA
    forward.proc.kill()
    forward.proc.wait()
    eq('5 MiB が元と同じ', same, dict.fromkeys(('run', 'send', 'get', 'forward'), True))

    # 項目が多いので、1 行にまとめて出す（受領証に残る長さには上限がある）
    got = {'ls に g1 がある': ' g1\n' in naisen('ls').out}
    os.makedirs(peer.path('sub'), exist_ok=True)
    r = naisen('run', '-C', 'sub', 'pwd')
    got['run -C sub pwd'] = (r.code, r.out == peer.path('sub') + '\n')
    r = naisen('run', 'echo o; echo e >&2; exit 3')
    got['run … exit 3'] = (r.code, r.out, r.err)
    got['Ctrl-C'] = cancelled(me, binary)
    me.write('ow', 'new')
    peer.write('ow', 'old')
    got['send'] = (naisen('send', 'ow').code, peer.read('ow'))
    got['send -f'] = (naisen('send', '-f', 'ow').code, peer.read('ow'))
    r = naisen('status')
    got['status'] = (r.code, '通話中' in r.out and 'できること' in r.out)
    eq('ほかの仕事', got, {
        'ls に g1 がある': True, 'run -C sub pwd': (0, True),
        'run … exit 3': (3, 'o\n', 'e\n'), 'Ctrl-C': 130,
        'send': (1, b'old'), 'send -f': (0, b'new'), 'status': (0, True)})
    for side, names in ((me, ('s1', 'g2', 'ow')), (peer, ('g1', 's2', 'ow'))):
        for name in names:
            os.remove(side.path(name))


def ac_0007_04():
    old = need('NAISEN_BIN_7C1CC4A')
    for name, caller, listener in (('new-old', BIN, old), ('old-new', old, BIN)):
        show('組み合わせ', '今の版から 7c1cc4a へ' if caller == BIN else '7c1cc4a から今の版へ')
        p = TerminalPair(name, caller, listener)
        every_kind(p.a, p.b, caller)
        every_kind(p.b, p.a, listener)
        p.hang_up(caller)

        p = TerminalPair(name + '-limited', caller, listener, '--allow', 'run,get')
        has('発信側の画面', p.a.screen, 'こちらが相手でできること: run、get')
        has('着信側の画面', p.line.screen, '相手がこちらでできること: run、get')
        p.a.write('f', 'F')
        p.b.write('g', 'G')
        r = p.a.naisen('send', 'f', binary=caller)
        eq('send の終了コード', r.code, 1)
        has('send の標準エラー出力', r.err, '相手は send を許していません')
        eq('相手側に f がある', p.b.has('f'), False)
        eq('run echo ok の標準出力', p.a.naisen('run', 'echo', 'ok', binary=caller).out, 'ok\n')
        eq('get の終了コード', p.a.naisen('get', 'g', binary=caller).code, 0)
        eq('受け取った g', p.a.read('g'), b'G')
        p.hang_up(caller)


def ac_0007_05():
    old = need('NAISEN_BIN_7C1CC4A')
    for phone, command in ((old, BIN), (BIN, old)):
        show('組み合わせ', '電話が今の版、コマンドが 7c1cc4a' if phone == BIN else '電話が 7c1cc4a、コマンドが今の版')
        with Pair(connect=False, binary=phone, host='127.0.0.2') as p:
            p.connect(binary=phone)
            for me, peer in ((p.a, p.b), (p.b, p.a)):
                for side in (me, peer):
                    for name in ('f', 'g'):
                        if side.has(name):
                            os.remove(side.path(name))
                me.write('f', 'DATA')
                peer.write('g', 'GG')
                results = {}
                for args in (['status'], ['list', '@127.0.0.2'], ['run', 'echo', 'ok'], ['send', 'f'],
                             ['send', '-f', 'f'], ['get', 'g'], ['ls']):
                    if '-f' in args:
                        eq('送った f', peer.read('f'), b'DATA')
                        me.write('f', 'DATA2')
                    results[' '.join(args)] = me.naisen(*args, binary=command)
                codes = {k: r.code for k, r in results.items()}
                eq('終了コード', codes, dict.fromkeys(codes, 0))
                has('status', results['status'].out, '通話中')
                has('list', results['list @127.0.0.2'].err, f'{p.number}@127.0.0.2')
                eq('run echo ok の標準出力', results['run echo ok'].out, 'ok\n')
                eq('（上書きした f, 受け取った g）', (peer.read('f'), me.read('g')), (b'DATA2', b'GG'))
                eq('run sleep 60 を取り消した終了コード', cancelled(me, command), 130)
            hang_up(p.a, p.b, command)


# ---------------------------------------------------------------- 枠を直接送る

def ac_0007_06():
    with Pair(connect=False) as p:
        wire = Wire(p.number)
        for stream, command, result in ((1, 'echo hi; exit 3', {'t': 'result', 'id': 1, 'code': 3}),
                                        (3, 'echo hi', {'t': 'result', 'id': 3})):
            wire.run(stream, command)
            eq(f'番号 {stream} で返った枠', wire.stream(stream), [({'t': 'stdout', 'id': stream}, b'hi\n'), (result, b'')])


def ac_0007_07():
    with Pair(connect=False) as p:
        wire = Wire(p.number)
        wire.send({'t': 'open', 'id': 1, 'op': 'nope'})
        result = wire.result(1)
        ok('nope への result', result, '知らない依頼です' in result.get('err', ''))
        wire.run(3, 'echo hi')
        eq('続けて頼んだ run の出力', wire.stream(3)[0][1], b'hi\n')


def ac_0007_08():
    frames = (('ヘッダーが 1 MiB を超える枠', struct.pack('>II', MIB + 1, 0)),
              ('データが 1 MiB を超える枠', struct.pack('>II', 2, MIB + 1) + b'{}'),
              ('JSON でないヘッダーの枠', frame(b'not json')))
    with Pair(connect=False) as p:
        for count, (name, data) in enumerate(frames, 1):
            wire = Wire(p.number)
            wire.conn.sendall(data)
            wait(lambda: wire.closed, 8, '通話が切れる')
            eq(f'{name}の後に届いた枠', wire.frames, [])
            wait(lambda: p.b.screen.count('通話が切れました') == count
                 and p.b.screen.count('で着信を待っています') == count, 5, lambda: p.b.screen)
            show(f'{name}の後の内線の画面', p.b.screen.strip().split('\n')[-2:])
        p.connect()
        eq('次の通話の run echo ok の標準出力', p.a.naisen('run', 'echo', 'ok').out, 'ok\n')


def ac_0007_09():
    with Pair(connect=False) as p:
        wire = Wire(p.number)
        wire.run(1, 'head -c 2097152 /dev/zero')
        time.sleep(2)
        largest = max(len(data) for header, data in wire.frames if header['t'] == 'stdout')
        ok('stdout の枠の最大のバイト数', largest, largest <= 32768)
        eq('流量を返す前に届いた合計', wire.received(), MIB)
        wire.send({'t': 'window', 'id': 1, 'win': MIB})
        eq('result', wire.result(1), {'t': 'result', 'id': 1})
        eq('流量を返した後の合計', wire.received(), 2 * MIB)
        largest = max(len(data) for header, data in wire.frames if header['t'] == 'stdout')
        ok('流量を返した後も含めた、stdout の枠の最大のバイト数', largest, largest <= 32768)


def ac_0007_10():
    with Pair(connect=False) as p:
        wire = Wire(p.number)
        wire.send({'t': 'open', 'id': 1, 'op': 'run', 'cmd': 'cat'})
        for _ in range(10):
            wire.send({'t': 'stdin', 'id': 1}, b'x' * 30720)
        windows = wait(lambda: wire.of('window'), 5, 'window の枠')
        ok('返った window の枠', windows, all(h['id'] == 1 and h['win'] >= 262144 for h in windows))
        wire.send({'t': 'stdin-eof', 'id': 1})
        wire.result(1)
        eq('cat が返したバイト数', wire.received(), 307200)


def ac_0007_11():
    with Pair(connect=False) as p:
        wire = Wire(p.number)
        numbers = []
        for i in (0, 1):
            wait(lambda: '通話中' in p.b.naisen('status').out)
            run = p.b.popen('run', 'true')
            stream = wait(lambda: wire.of('open')[i:], 5, 'open の枠')[0]['id']
            numbers.append(stream)
            wire.send({'t': 'result', 'id': stream})
            eq(f'{i + 1} 回目の naisen run の終了コード', run.wait(5), 0)
        eq('open の枠の番号', numbers, [2, 4])


def ac_0007_12():
    with Pair(connect=False) as p:
        wire = Wire(p.number)
        wire.run(1, 'true')
        wire.result(1)
        wire.send({'t': 'stdin', 'id': 1}, b'zzz')
        wire.run(3, 'echo hi')
        eq('番号 3 で返った枠', wire.stream(3),
           [({'t': 'stdout', 'id': 3}, b'hi\n'), ({'t': 'result', 'id': 3}, b'')])


def ac_0007_13():
    for name in ('発信側', '着信側'):
        with Pair() as p:
            run = p.a.popen('run', 'sleep 60')
            wait(lambda: commands('sleep 60'))
            start = time.time()
            (p.a if name == '発信側' else p.b).naisen('hangup')
            code = run.wait(5)
            seconds = round(time.time() - start, 2)
            ok(f'{name}で切ってから終わるまでの秒数', seconds, seconds <= 5)
            eq(f'{name}で切ったときの naisen run の終了コード', code, 255)
            wait(lambda: not commands('sleep 60'), 3, '相手側の sleep が止まる')
            eq('相手側に残ったプロセス', commands('sleep 60'), [])


def ac_0007_14():
    with Pair() as p:
        run = p.a.popen('run', 'sleep 60')
        wait(lambda: commands('sleep 60'))
        run.kill()
        run.wait()
        wait(lambda: not commands('sleep 60'), 3, '相手側の sleep が止まる')
        eq('相手側に残ったプロセス', commands('sleep 60'), [])
        eq('続けて頼んだ run echo ok の標準出力', p.a.naisen('run', 'echo', 'ok').out, 'ok\n')
