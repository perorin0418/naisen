"""FEAT-0004-RUN 相手側でコマンドを実行する

AC-0004-18〜21（文字コードの変換の部品）は、部品の Go のテストで確かめるので、ここには無い。
"""

import os
import pty
import signal
import time

from common import commands, eq, has, ok, show, wait
from work.lib import DATA, Pair, Wire


def ac_0004_01():
    with Pair() as p:
        for code in (0, 3, 255):
            eq(f'exit {code} の終了コード', p.a.naisen('run', f'exit {code}').code, code)


def ac_0004_02():
    with Pair() as p:
        for command, want in (('kill -9 $$', 143), ("sh -c 'kill -9 $$'; exit $?", 137)):
            eq(f'{command} の終了コード', p.a.naisen('run', command).code, want)


def ac_0004_03():
    with Pair() as p:
        r = p.a.naisen('run', '-C', 'nodir', 'true')
        has('標準エラー出力', r.err, '実行できません: ')
        eq('終了コード', r.code, 127)


def ac_0004_04():
    with Pair(env_b={'NAISEN_SHELL': '/no/such'}) as p:
        r = p.a.naisen('run', 'true')
        has('標準エラー出力', r.err, '実行できません: ')
        eq('終了コード', r.code, 127)


def ac_0004_05():
    with Pair(connect=False) as p:
        for name, side in (('電話が無い側', p.a), ('通話していない電話がある側', p.b)):
            r = side.naisen('run', 'true')
            show(f'標準エラー出力（{name}）', r.err)
            eq(f'終了コード（{name}）', r.code, 255)


def ac_0004_06():
    with Pair() as p:
        for args in (['run'], ['run', '--bad', 'true'], ['run', '-h']):
            eq(f'naisen {" ".join(args)} の終了コード', p.a.naisen(*args).code, 2)
        r = p.a.naisen('run', 'echo', '-h')
        eq('naisen run echo -h の（終了コード, 標準出力）', (r.code, r.out), (0, '-h\n'))


def ac_0004_07():
    with Pair() as p:
        run = p.a.popen('run', 'sleep 61')
        wait(lambda: commands('sleep 61'))
        p.b.phone.kill()
        _, err = run.communicate(timeout=10)
        show('標準エラー出力', err.decode())
        eq('終了コード', run.returncode, 255)


def ac_0004_08():
    with Pair() as p:
        run = p.a.popen('run', 'while :; do echo line; done')
        eq('読んだ 1 行', run.stdout.readline(), b'line\n')
        running = len(commands('echo line'))
        ok('閉じる前に相手側で動いているコマンドの数', running, running >= 1)
        run.stdout.close()
        run.wait(10)
        eq('naisen run を終わらせたシグナル', signal.Signals(-run.returncode).name, 'SIGPIPE')
        wait(lambda: not commands('echo line'), 5, '相手側のコマンドが止まる')
        eq('相手側に残ったコマンド', commands('echo line'), [])


def ac_0004_09():
    with Pair() as p:
        run = p.a.popen('run', 'sleep 60 & wait')
        wait(lambda: len(commands('sleep 60')) >= 2)  # シェルと sleep
        run.send_signal(signal.SIGINT)
        eq('終了コード', run.wait(10), 130)
        wait(lambda: not commands('sleep 60'), 3, '相手側の子のプロセスが止まる')
        eq('相手側に残ったプロセス', commands('sleep 60'), [])


def ac_0004_10():
    with Pair() as p:
        run = p.a.popen('run', 'sleep', '60')
        wait(lambda: commands('sleep 60'))
        time.sleep(0.3)
        run.send_signal(signal.SIGTERM)
        eq('終了コード', run.wait(10), 130)
        time.sleep(0.3)
        eq('相手側に残ったプロセス', commands('sleep 60'), [])


def shell_ended():
    """シェルが終わって、裏の sleep だけが残るまで待つ"""
    wait(lambda: commands('sleep 30') == ['sleep 30'], 5, 'sleep だけが残る')


def ac_0004_11():
    with Pair() as p:
        start = time.time()
        run = p.a.popen('run', 'sleep 30 & exit 0')
        shell_ended()
        run.send_signal(signal.SIGINT)
        code = run.wait(10)
        seconds = round(time.time() - start, 2)
        eq('終了コード', code, 130)
        ok('終わるまでの秒数', seconds, 2.5 < seconds < 8)
        eq('相手側に残ったプロセス', commands('sleep 30'), ['sleep 30'])


def ac_0004_12():
    with Pair() as p:
        run = p.a.popen('run', 'sleep 30 & exit 0')
        shell_ended()
        run.send_signal(signal.SIGINT)
        screen = run.stderr.readline().decode() + run.stderr.readline().decode()
        has('1 回目の後の標準エラー出力', screen, '取り消しています')
        start = time.time()
        run.send_signal(signal.SIGINT)
        code = run.wait(10)
        seconds = round(time.time() - start, 2)
        eq('終了コード', code, 130)
        ok('2 回目から終わるまでの秒数', seconds, seconds < 1)


def ac_0004_13():
    with Pair() as p:
        for command, want in (('sleep 30 & exit 0', 255), ('sleep 30 & exit 3', 3)):
            r = p.a.naisen('run', command)
            eq(f'{command} の終了コード', r.code, want)
            ok(f'{command} の秒数', r.seconds, r.seconds < 10)


def stalled(p):
    """出力の途中で流量が尽きたまま 5 秒待つ"""
    wire = Wire(p.number)
    wire.run(1, 'head -c 1052000 /dev/zero')
    time.sleep(5)
    show('5 秒の間に届いた stdout のバイト数', wire.received())
    eq('5 秒の間に届いた stdout のほかの枠', [h for h, _ in wire.frames if h['t'] != 'stdout'], [])
    return wire


def ac_0004_14():
    with Pair(connect=False) as p:
        wire = stalled(p)
        wire.send({'t': 'window', 'id': 1, 'win': wire.received()})
        eq('流量を返した後の result の code', wire.result(1).get('code'), 255)
        show('届いた stdout の合計', wire.received())


def ac_0004_15():
    with Pair(connect=False) as p:
        wire = stalled(p)
        start = time.time()
        wire.send({'t': 'cancel', 'id': 1})
        code = wire.result(1).get('code')
        seconds = round(time.time() - start, 3)
        ok('cancel の後の result の code', code, code in (130, 255))
        ok('送ってから result までの秒数', seconds, seconds < 2)


def ac_0004_16():
    with Pair() as p:
        r = p.a.naisen('run', 'echo out; echo err >&2')
        eq('標準出力', r.stdout, b'out\n')
        eq('標準エラー出力', r.stderr, b'err\n')
        eq('終了コード', r.code, 0)


def ac_0004_17():
    with Pair() as p:
        p.b.write('x.bin', DATA)
        r = p.a.naisen('run', 'cat x.bin')
        show('標準出力', r.stdout)
        eq('標準出力が元のデータと同じ', r.stdout == DATA, True)
        eq('終了コード', r.code, 0)


def ac_0004_22():
    with Pair() as p:
        with open(p.a.write('x.bin', DATA), 'rb') as f:
            r = p.a.naisen('run', 'cat', stdin=f)
        show('標準出力', r.stdout)
        eq('標準出力がファイルと同じ', r.stdout == DATA, True)
        eq('終了コード', r.code, 0)


def ac_0004_23():
    with Pair() as p:
        r = p.a.naisen('run', '-n', 'cat', input=b'data')
        eq('（終了コード, 標準出力, 標準エラー出力）', (r.code, r.stdout, r.stderr), (0, b'', b''))


def ac_0004_24():
    with Pair() as p:
        name = p.a.write('x.bin', DATA)
        codes = []
        for _ in range(5):
            with open(name, 'rb') as f:
                codes.append(p.a.naisen('run', 'true', stdin=f, timeout=20).code)
        eq('終了コード（ファイルから、5 回）', codes, [0] * 5)
        eq('終了コード（パイプから）', p.a.naisen('run', 'true', input=DATA, timeout=20).code, 0)


def ac_0004_25():
    master, slave = pty.openpty()
    with Pair() as p:
        r = p.a.naisen('run', 'cat', stdin=slave, timeout=10)
        eq('（終了コード, 標準出力, 標準エラー出力）', (r.code, r.stdout, r.stderr), (0, b'', b''))
    os.close(master)
    os.close(slave)


def ac_0004_26():
    with Pair() as p:
        eq('標準出力', p.a.naisen('run', '--', 'echo', 'a  b', 'c').out, 'a b c\n')


def ac_0004_27():
    with Pair() as p:
        os.mkdir(p.b.path('sub'))
        for args, want in ((['pwd'], p.b.dir), (['-C', 'sub', 'pwd'], p.b.path('sub')), (['-C', '~', 'pwd'], p.b.home)):
            eq(f'naisen run {" ".join(args)} の標準出力', p.a.naisen('run', *args).out, want + '\n')


def ac_0004_28():
    with Pair(env_b={'NAISEN_SHELL': 'echo X'}) as p:
        eq('標準出力', p.a.naisen('run', 'a', 'b').out, 'X a b\n')


def ac_0004_29():
    for args, want in (([], '← 相手が実行: true'),
                       (['--allow', 'get'], '← 相手の依頼を断りました: 相手は run を許していません'),
                       (['--allow-cmd', 'echo'], '← 相手の実行を断りました: true（')):
        with Pair(args) as p:
            p.a.naisen('run', 'true')
            time.sleep(0.2)
            lines = [x for x in p.b.screen.replace('\r', '').split('\n') if x.startswith('← ')]
            ok(f'受ける側の画面の知らせ（{args}）', lines, len(lines) == 1 and lines[0].startswith(want))


def ac_0004_30():
    with Pair(['--allow-cmd', 'nosuch']) as p:
        r = p.a.naisen('run', 'nosuch')
        has('標準エラー出力', r.err, '実行できません: ')
        eq('終了コード', r.code, 127)


def ac_0004_31():
    with Pair(['--allow-cmd', 'echo'], env_b={'NAISEN_SHELL': 'echo X'}) as p:
        r = p.a.naisen('run', 'echo', 'a')
        eq('（終了コード, 標準出力）', (r.code, r.out), (0, 'a\n'))


def ac_0004_32():
    with Pair(['--allow-cmd', 'echo']) as p:
        r = p.a.naisen('run', 'touch', 'f')
        show('標準エラー出力', r.err)
        eq('終了コード', r.code, 126)
        time.sleep(0.2)
        eq('f ができた', p.b.has('f'), False)


def ac_0004_33():
    with Pair(['--allow-cmd', 'pwd']) as p:
        os.mkdir(p.b.path('sub'))
        r = p.a.naisen('run', '-C', 'sub', 'pwd')
        eq('（終了コード, 標準出力）', (r.code, r.out), (0, p.b.path('sub') + '\n'))
