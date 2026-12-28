"""電話（FEAT-0001・0002・0003・0008）の受入基準の部品。naisen を端末つき・端末なしで動かし、画面を読む。"""

import fcntl
import os
import pty
import pwd
import re
import socket
import subprocess
import termios
import threading
import time

import common
from common import ROOT, frame, read_frame

ME = pwd.getpwuid(os.getuid()).pw_name
HOST = socket.gethostname()


def path(name):
    """作業場所の下のディレクトリ。無ければ作る"""
    p = os.path.join(ROOT, name)
    os.makedirs(p, exist_ok=True)
    return p


def make_env(sock, extra=None):
    """sock は制御ソケットの置き場の名前。同じ名前なら、naisen どうしが同じマシンの電話として見つけ合う"""
    env = {'HOME': path('home'), 'NAISEN_SOCK_DIR': os.path.join(ROOT, sock)}
    env.update(extra or {})
    return common.base_env(**env)


class Phone:
    """動かしている naisen。

    tty=True なら標準入出力とも端末（制御端末つき）で動かし、type() で入力する。
    split=True なら、端末で動かしながら標準出力だけを分けて読む。
    """

    def __init__(self, *args, sock='s1', cwd=None, tty=False, env=None, argv=None, split=False):
        self.out = b''
        self.err = b''
        self._readers = []
        options = dict(cwd=cwd or path('cwd'), env=make_env(sock, env), start_new_session=True)
        argv = argv or [common.BIN, *args]
        if tty:
            self._master, slave = pty.openpty()
            self.proc = subprocess.Popen(
                argv, stdin=slave, stdout=subprocess.PIPE if split else slave, stderr=slave,
                preexec_fn=lambda: fcntl.ioctl(0, termios.TIOCSCTTY, 0), **options)
            os.close(slave)
            self._read(self._master, 'err')
            if split:
                self._read(self.proc.stdout.fileno(), 'out')
        else:
            self.proc = subprocess.Popen(
                argv, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, **options)
            self._read(self.proc.stdout.fileno(), 'out')
            self._read(self.proc.stderr.fileno(), 'err')

    def _read(self, fd, name):
        def loop():
            while True:
                try:
                    data = os.read(fd, 65536)
                except OSError:
                    return
                if not data:
                    return
                setattr(self, name, getattr(self, name) + data)
        t = threading.Thread(target=loop, daemon=True)
        t.start()
        self._readers.append(t)

    @property
    def screen(self):
        """画面（標準エラー出力。端末なら標準出力も）に出たもの"""
        return self.err.decode('utf8', 'replace')

    def mark(self):
        """今の画面の終わり。since・wait に渡すと、これより後だけを見る"""
        return len(self.err)

    def since(self, mark):
        return self.err[mark:].decode('utf8', 'replace')

    def wait(self, word, timeout=10, mark=0):
        common.wait(lambda: word in self.since(mark), timeout,
                    lambda: f'「{word}」が出ない: 画面={self.since(mark)!r} 終了コード={self.proc.poll()}')
        return self.since(mark)

    def type(self, keys):
        os.write(self._master, keys if isinstance(keys, bytes) else keys.encode())

    def exit_code(self, timeout=10):
        """終わるのを待って終了コードを返す"""
        code = self.proc.wait(timeout)
        for t in self._readers:
            t.join(1)
        return code

    def running(self):
        return self.proc.poll() is None

    def signal(self, number):
        self.proc.send_signal(number)


class Result:
    def __init__(self, args, proc):
        self.args = args
        self.code = proc.returncode
        self.out = proc.stdout.decode('utf8', 'replace')
        self.err = proc.stderr.decode('utf8', 'replace')

    @property
    def summary(self):
        return self.code, self.out, self.err


def naisen(*args, sock='s1', cwd=None, env=None, timeout=20):
    """naisen を 1 回動かして、終わるのを待つ"""
    return Result(args, subprocess.run(
        [common.BIN, *args], stdin=subprocess.DEVNULL, capture_output=True, cwd=cwd or path('cwd'),
        env=make_env(sock, env), timeout=timeout, start_new_session=True))


def listen(*args, **options):
    """内線を起動し、起動の知らせが出終わるまで待つ"""
    phone = Phone(*args, **options)
    limited = '--allow-cmd' in args or '--allow' in args and args[args.index('--allow') + 1]
    if limited:
        phone.wait('相手がこちらでできること')
    elif '--auto' in args:
        phone.wait('確かめずに受けます')
    else:
        phone.wait('でかけられます')
    time.sleep(0.05)
    return phone


def call(*args, sock='c1', **options):
    """電話をかけ、通話が始まるまで待つ"""
    phone = Phone('call', *args, sock=sock, **options)
    phone.wait('通話を始めました')
    phone.wait('naisen(' if options.get('tty') else '切るには naisen hangup')
    time.sleep(0.05)
    return phone


def send(number, header):
    """番号に枠を 1 つ直接送り、返った枠のヘッダーを返す。返さずに閉じたら None"""
    conn = socket.create_connection(('127.0.0.1', 7650 + number), 5)
    conn.sendall(frame(header))
    try:
        return read_frame(conn)[0]
    except EOFError:
        return None


def listening(port):
    """そのポートで待ち受けている（IPv4 の）アドレス"""
    found = []
    with open('/proc/net/tcp') as f:
        for line in f.read().splitlines()[1:]:
            fields = line.split()
            address, number = fields[1].split(':')
            if int(number, 16) == port and fields[3] == '0A':
                found.append(socket.inet_ntoa(int(address, 16).to_bytes(4, 'little')))
    return found


def serve(port, handler):
    """127.0.0.1 の TCP で待ち、接続ごとに handler(conn) を別のスレッドで呼ぶ"""
    server = socket.create_server(('127.0.0.1', port))

    def loop():
        while True:
            try:
                conn, _ = server.accept()
            except OSError:
                return
            threading.Thread(target=handler, args=(conn,), daemon=True).start()
    threading.Thread(target=loop, daemon=True).start()
    return server


class FakePhone:
    """偽の内線。問い合わせには info、発信には welcome（answer があればそれ）を返す"""

    def __init__(self, port_number, version=3, number=None, busy=False, answer=None):
        self._calls = []  # 通話を切らないように持っておく
        me = dict(version=version, number=number or port_number, host='fh', user='fu', cwd='/fc', os='linux', busy=busy)

        def handle(conn):
            try:
                header, _ = read_frame(conn)
            except EOFError:
                return
            if header['hello'].get('probe'):
                conn.sendall(frame({'t': 'info', 'hello': me}))
                conn.close()
                return
            self._calls.append(conn)
            conn.sendall(frame(answer or {'t': 'welcome', 'hello': me}))
        serve(7650 + port_number, handle)


def digits(screen, label):
    """画面の「確認コード: 1234（…」の値"""
    return re.search(label + r'(\w*)', screen)[1]
