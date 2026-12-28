"""通話の中の仕事（FEAT-0004〜0007・0009・0010）の受入基準の部品。電話の組、枠の直接のやり取り、TCP のサーバー。"""

import itertools
import os
import socket
import subprocess
import threading
import time

import common
from common import BIN, ROOT, eq, frame, read_frame, wait

# 0〜255 のすべてのバイトを含む 5 MiB のデータ
DATA = bytes(range(256)) * (5 * 4096)

_numbers = itertools.cycle(range(35, 50))
_pairs = itertools.count(1)


class Side:
    """電話の片側。作業ディレクトリ・HOME・制御ソケットの置き場を、側ごとに分ける"""

    def __init__(self, base, name, **env):
        self.dir = f'{base}/{name}'
        self.home = f'{base}/home-{name}'
        self.sock = f'{base}/sock-{name}'
        os.makedirs(self.dir)
        os.makedirs(self.home)
        self.env = common.base_env(HOME=self.home, NAISEN_SOCK_DIR=self.sock, **env)
        self.log = f'{base}/{name}.log'
        common.write(self.log)
        self.phone = None

    @property
    def screen(self):
        """電話の画面（標準出力と標準エラー出力）に出たもの"""
        return common.read(self.log).decode('utf8', 'replace')

    def start(self, *args, binary=BIN, **options):
        """電話（待ち受けか発信）を起動する"""
        with open(self.log, 'ab') as log:
            self.phone = subprocess.Popen([binary, *args], cwd=self.dir, env=self.env, stdin=subprocess.DEVNULL,
                                          stdout=log, stderr=subprocess.STDOUT, **options)

    def popen(self, *args, binary=BIN, **options):
        """naisen を起動し、終わるのを待たずに返す"""
        settings = dict(stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                        cwd=self.dir, env=self.env)
        settings.update(options)
        return subprocess.Popen([binary, *args], **settings)

    def naisen(self, *args, binary=BIN, timeout=60, **options):
        """naisen を 1 回動かして、終わるのを待つ"""
        settings = dict(cwd=self.dir, env=self.env)
        if 'input' not in options:
            settings['stdin'] = subprocess.DEVNULL
        settings.update(options)
        start = time.time()
        r = subprocess.run([binary, *args], capture_output=True, timeout=timeout, **settings)
        r.seconds = round(time.time() - start, 2)
        r.code = r.returncode
        r.out = r.stdout.decode('utf8', 'replace')
        r.err = r.stderr.decode('utf8', 'replace')
        return r

    def path(self, name):
        return f'{self.dir}/{name}'

    def write(self, name, data='', mode=None, mtime=None):
        """作業ディレクトリにファイルを置く。途中のディレクトリも作る"""
        p = self.path(name)
        os.makedirs(os.path.dirname(p), exist_ok=True)
        common.write(p, data)
        if mode is not None:
            os.chmod(p, mode)
        if mtime is not None:
            os.utime(p, (mtime, mtime))
        return p

    def sparse(self, name, size):
        """中身の無い、大きさだけのファイルを置く"""
        p = self.write(name)
        os.truncate(p, size)
        return p

    def read(self, name):
        return common.read(self.path(name))

    def has(self, name):
        return os.path.lexists(self.path(name))

    def mode(self, name):
        return oct(os.stat(self.path(name)).st_mode & 0o7777)


class Pair:
    """--auto の内線 b と、そこにかける発信側 a。a.naisen('run', …) のコマンドは b の側で動く。

    listen_args は b に付ける引数、env_a・env_b は側ごとの環境変数。connect=False なら、かけずに b だけを起動する。
    """

    def __init__(self, listen_args=(), env_a=None, env_b=None, connect=True, host='127.0.0.1', binary=BIN, umask=-1):
        self.dir = f'{ROOT}/{next(_pairs)}'
        self.host = host
        self.number = next(_numbers)
        self.a = Side(self.dir, 'a', **(env_a or {}))
        self.b = Side(self.dir, 'b', **(env_b or {}))
        self.b.start('--auto', '--bind', host, '--number', str(self.number), *listen_args, binary=binary, umask=umask)
        wait(lambda: 'あなたの番号は' in self.b.screen, 10, lambda: '内線の起動: ' + self.b.screen)
        if connect:
            self.connect()

    def connect(self, binary=BIN):
        """a から b にかけ、両側で通話が始まるまで待つ"""
        def counts():
            return [side.screen.count('通話を始めました') for side in (self.a, self.b)]
        before = counts()
        self.a.start('call', f'{self.number}@{self.host}', binary=binary)
        wait(lambda: all(now > old for now, old in zip(counts(), before)), 10, lambda: '発信: ' + self.a.screen)

    def __enter__(self):
        return self

    def __exit__(self, *_):
        for side in (self.a, self.b):
            if side.phone and side.phone.poll() is None:
                side.phone.kill()
                side.phone.wait()


# ---------------------------------------------------------------- 枠を直接送る

class Wire:
    """版 3 の発信の枠を直接送って、--auto の内線と通話する。届いた枠は frames にためる（流量は返さない）"""

    def __init__(self, number):
        self.conn = socket.create_connection(('127.0.0.1', 7650 + number), 5)
        self.conn.settimeout(60)
        self.conn.sendall(frame(common.hello()))
        eq('発信の枠への答え', read_frame(self.conn)[0]['t'], 'welcome')
        self.frames = []
        self.closed = False
        threading.Thread(target=self._read, daemon=True).start()

    def _read(self):
        try:
            while True:
                self.frames.append(read_frame(self.conn))
        except (EOFError, OSError):
            self.closed = True

    def send(self, header, data=b''):
        self.conn.sendall(frame(header, data))

    def run(self, stream, command):
        """run を頼み、標準入力をすぐに終わらせる"""
        self.send({'t': 'open', 'id': stream, 'op': 'run', 'cmd': command})
        self.send({'t': 'stdin-eof', 'id': stream})

    def of(self, kind):
        return [header for header, _ in self.frames if header['t'] == kind]

    def result(self, stream, timeout=8):
        """流れ stream の result の枠が来るのを待って返す"""
        return wait(lambda: [h for h in self.of('result') if h['id'] == stream], timeout, 'result の枠')[0]

    def stream(self, stream):
        """流れ stream の枠を、result が来るのを待ってすべて返す"""
        self.result(stream)
        return [(h, data) for h, data in self.frames if h['id'] == stream]

    def received(self):
        """stdout の枠で届いたバイト数"""
        return sum(len(data) for header, data in self.frames if header['t'] == 'stdout')


# ---------------------------------------------------------------- TCP

def echo(conn):
    """受けたものをそのまま返し、相手が送り終えたら閉じる"""
    try:
        while True:
            data = conn.recv(65536)
            if not data:
                break
            conn.sendall(data)
        conn.shutdown(socket.SHUT_WR)
    except OSError:
        pass
    conn.close()


class Server:
    """127.0.0.1 の TCP のサーバー。accepted は受けた接続の数"""

    def __init__(self, handler=echo, port=0):
        self.accepted = 0
        self._handler = handler
        self._listener = socket.create_server(('127.0.0.1', port), backlog=16)
        self.port = self._listener.getsockname()[1]
        threading.Thread(target=self._loop, daemon=True).start()

    def _loop(self):
        while True:
            conn, _ = self._listener.accept()
            self.accepted += 1
            threading.Thread(target=self._handler, args=(conn,), daemon=True).start()
