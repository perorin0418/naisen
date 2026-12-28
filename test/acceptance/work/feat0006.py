"""FEAT-0006-FORWARD TCP を転送する"""

import re
import signal
import socket
import threading
import time

from common import eq, has, ok, show, wait
from work.lib import BIN, DATA, Pair, Server


class Forward:
    """動かしている naisen forward。address は待ち受けているところ、screen は標準エラー出力"""

    def __init__(self, side, *args, binary=BIN):
        self.proc = side.popen('forward', *args, binary=binary)
        self._lines = []
        threading.Thread(target=self._read, daemon=True).start()
        m = wait(lambda: re.search(r'(\d+\.\d+\.\d+\.\d+|\[::\]):(\d+) → ', self.screen), 5,
                 lambda: '転送の始まり: ' + self.screen)
        self.address = (m[1], int(m[2]))

    def _read(self):
        for line in self.proc.stderr:
            self._lines.append(line.decode())

    @property
    def screen(self):
        return ''.join(self._lines)

    def connect(self, host=None):
        conn = socket.create_connection((host or self.address[0], self.address[1]), 5)
        conn.settimeout(10)
        return conn


def exchange(conn, data):
    """data を送って書く向きを閉じ、返ってきたものを最後まで読む"""
    def send():
        conn.sendall(data)
        conn.shutdown(socket.SHUT_WR)
    sender = threading.Thread(target=send)
    sender.start()
    answer = bytearray()
    while True:
        chunk = conn.recv(65536)
        if not chunk:
            break
        answer += chunk
    sender.join()
    conn.close()
    return bytes(answer)


def closed(conn):
    """何も届かずに閉じられたか"""
    try:
        return conn.recv(10) == b''
    except ConnectionResetError:
        return True


def ac_0006_01():
    server = Server()
    data = [DATA, DATA[::-1]]
    answers = [None, None]
    with Pair() as p:
        forward = Forward(p.a, '0', f'127.0.0.1:{server.port}')

        def work(i):
            answers[i] = exchange(forward.connect(), data[i])
        threads = [threading.Thread(target=work, args=(i,)) for i in (0, 1)]
        for t in threads:
            t.start()
        for t in threads:
            t.join(30)
        for i in (0, 1):
            show(f'接続 {i + 1} で返ったもの', answers[i])
            eq(f'接続 {i + 1} で送ったものと同じ', answers[i] == data[i], True)
        eq('サーバーが受けた接続の数', server.accepted, 2)


def ac_0006_02():
    def answer_after_eof(conn):
        size = 0
        while True:
            chunk = conn.recv(65536)
            if not chunk:
                break
            size += len(chunk)
        conn.sendall(b'got %d ' % size + DATA)
        conn.close()
    server = Server(answer_after_eof)
    with Pair() as p:
        forward = Forward(p.a, '0', f'127.0.0.1:{server.port}')
        answer = exchange(forward.connect(), b'z' * 100000)
        show('受け取った返事', answer)
        eq('返事の始まり', answer[:11], b'got 100000 ')
        eq('返事の残りが、サーバーの出したものと同じ', answer[11:] == DATA, True)


def ac_0006_03():
    server = Server()
    with Pair() as p:
        forward = Forward(p.a, '0', f'127.0.0.1:{server.port}')
        stalled = forward.connect()
        sent, ended = [], []

        def push():
            try:
                while True:  # 返ってくるものを読まないので、いつか詰まる
                    stalled.sendall(DATA)
                    sent.append(1)
            except OSError as e:
                ended.append(repr(e))  # 詰まっている間に、下で閉じる
        threading.Thread(target=push, daemon=True).start()
        time.sleep(1.5)
        before = len(sent)
        data = DATA[:1 << 20]
        start = time.time()
        answer = exchange(forward.connect(), data)
        seconds = round(time.time() - start, 2)
        show('もう 1 つの接続で返ったもの', answer)
        eq('送ったものと同じ', answer == data, True)
        ok('秒数', seconds, seconds < 10)
        eq('読まない接続が（詰まったまま, 切れていない）', (len(sent) == before, ended), (True, []))
        eq('サーバーが受けた接続の数', server.accepted, 2)
        stalled.close()


def ac_0006_04():
    server = Server()
    with Pair() as p:
        forward = Forward(p.a, '0', str(server.port))
        eq('返ったもの', exchange(forward.connect(), b'hi'), b'hi')
        has('受ける側の画面', p.b.screen, f'← 相手が TCP を転送: localhost:{server.port}')


def ac_0006_05():
    with Pair(env_a={'NAISEN_BIND': '0.0.0.0'}) as p:
        for args, want in ((['0', '80'], '127.0.0.1'), (['--bind', '127.0.0.2', '0', '80'], '127.0.0.2')):
            forward = Forward(p.a, *args)
            has(f'naisen forward {" ".join(args)} の標準エラー出力', forward.screen, want + ':')
            ok('待ち受けるところ', forward.address, forward.address[0] == want and forward.address[1] != 0)


def ac_0006_06():
    server = Server()
    with Pair() as p:
        r = p.a.naisen('forward', str(server.port), '80', timeout=5)
        show('標準エラー出力', r.err)
        eq('終了コード', r.code, 1)


def ac_0006_07():
    with Pair() as p:
        for args in (['80'], ['70000', '80'], ['0', 'host:0'], ['0', 'host:http']):
            eq(f'naisen forward {" ".join(args)} の終了コード', p.a.naisen('forward', *args, timeout=5).code, 2)


def ac_0006_08():
    server = Server()
    with Pair() as p:
        forward = Forward(p.a, '--bind', '', '0', '80')
        # 宛先でサーバーが動いているもの。どちらのアドレスからも、中継までされる
        relay = Forward(p.a, '--bind', '', '0', f'127.0.0.1:{server.port}')
        for host in ('127.0.0.1', '127.0.0.7'):
            forward.connect(host).close()
            show(f'{host} から', 'つながった')
            eq(f'{host} から中継して返ったもの', exchange(relay.connect(host), b'hi'), b'hi')


def ac_0006_09():
    with Pair() as p:
        forward = Forward(p.a, '0', '80')
        forward.proc.send_signal(signal.SIGINT)
        code = forward.proc.wait(5)
        eq('naisen forward を終わらせたシグナル', signal.Signals(-code).name if code < 0 else code, 'SIGINT')


def ac_0006_10():
    with socket.create_server(('127.0.0.1', 0)) as s:
        port = s.getsockname()[1]
    with Pair() as p:
        forward = Forward(p.a, '0', f'127.0.0.1:{port}')
        eq('接続が閉じた', closed(forward.connect()), True)
        wait(lambda: 'からの接続: ' in forward.screen, 5, lambda: forward.screen)
        has('標準エラー出力', forward.screen, 'からの接続: つなげません: ')
        has('受ける側の画面', p.b.screen, '← つなげませんでした')
        Server(port=port)
        eq('サーバーを動かした後の接続で返ったもの', exchange(forward.connect(), b'hi'), b'hi')


def ac_0006_11():
    server = Server()
    with Pair(['--allow', 'run']) as p:
        forward = Forward(p.a, '0', f'127.0.0.1:{server.port}')
        eq('接続が閉じた', closed(forward.connect()), True)
        time.sleep(0.3)
        has('標準エラー出力', forward.screen, 'からの接続: 相手は forward を許していません')
        eq('宛先のサーバーに来た接続の数', server.accepted, 0)


def ac_0006_12():
    server = Server()
    with Pair() as p:
        forward = Forward(p.a, '0', f'127.0.0.1:{server.port}')
        eq('切る前の接続で返ったもの', exchange(forward.connect(), b'1'), b'1')
        # 発信側の naisen hangup の終了コードは見ない（電話のプロセスが返事より先に終わることがある）
        p.a.naisen('hangup')
        p.a.phone.wait(5)
        eq('切れている間の接続が閉じた', closed(forward.connect()), True)
        eq('サーバーが受けた接続の数', server.accepted, 1)
        p.connect()
        eq('もう一度始めた後の接続で返ったもの', exchange(forward.connect(), b'2'), b'2')
        # 待ち受けた側は、通話が終わっても電話が残る（電話はあるが通話が無い）
        forward = Forward(p.b, '0', f'127.0.0.1:{server.port}')
        p.a.naisen('hangup')
        wait(lambda: '通話中' not in p.b.naisen('status').out)
        eq('待ち受けた側で、通話が無い間の接続が閉じた', closed(forward.connect()), True)
        wait(lambda: 'からの接続: ' in forward.screen, 5, lambda: forward.screen)
        has('待ち受けた側の標準エラー出力', forward.screen, 'からの接続: 通話中ではありません')


def ac_0006_13():
    with Pair(connect=False) as p:
        r = p.a.naisen('forward', '0', '80', timeout=5)
        show('naisen forward 0 80 の標準エラー出力', r.err)
        eq('naisen forward 0 80 の終了コード', r.code, 255)
        forward = Forward(p.a, '--line', '33', '0', '80')
        time.sleep(0.3)
        show('naisen forward --line 33 0 80 の標準エラー出力', forward.screen)
        eq('naisen forward --line 33 0 80 が動いている', forward.proc.poll() is None, True)


def ac_0006_14():
    with Pair(connect=False) as p:
        forward = Forward(p.a, '--line', '33', '0', '80')
        eq('接続が閉じた', closed(forward.connect()), True)
        message = '番号 33 の naisen はありません'
        wait(lambda: message in forward.screen, 5, lambda: forward.screen)
        has('標準エラー出力', forward.screen, message)
        eq('次の接続も閉じた', closed(forward.connect()), True)
        eq('naisen forward が動いている', forward.proc.poll() is None, True)
