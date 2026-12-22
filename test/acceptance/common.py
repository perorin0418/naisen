"""calls と work で共通の部品。実際の値の出力、バイナリの場所、通信の枠、後片付け。"""

import getpass
import hashlib
import json
import os
import re
import signal
import socket
import struct
import time

# リポジトリの場所は、このファイルの位置（test/acceptance/）から決める
REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

# 作業場所。run.py が受入基準ごとに 1 つ作って渡す。終わったら run.py が消す
ROOT = os.environ.get('NAISEN_AC_ROOT', '')

# 確かめる naisen
BIN = os.environ.get('NAISEN_BIN', '')

# 渡された naisen すべて（ほかの版も含む）
BINARIES = {value for name, value in os.environ.items() if name.startswith('NAISEN_BIN')}

# 親が SIGINT を無視する設定だと、子の naisen にも渡ってしまうので、既定に戻す
signal.signal(signal.SIGINT, signal.default_int_handler)


class Skip(Exception):
    """この環境では確かめられない（合格にしない）"""


def need(name):
    """環境変数で渡されたもの（ほかの版のバイナリなど）の場所を返す"""
    value = os.environ.get(name)
    if not value:
        raise Skip(f'環境変数 {name} が無い')
    return value


# ---------------------------------------------------------------- 実際の値

_MAX = 300


def _user():
    try:
        return getpass.getuser()
    except (KeyError, OSError):
        return ''


def text(value):
    """値を 1 行の文にする。長いものは縮め、動かすたびに変わる場所と名前は印に置き換える"""
    if isinstance(value, (bytes, bytearray)) and len(value) > 100:
        return f'{len(value)} バイト（SHA-256 {hashlib.sha256(value).hexdigest()[:16]}…）'
    s = repr(value)
    if ROOT:
        s = s.replace(ROOT, '<作業場所>')
    for name, mark in ((socket.gethostname(), '<ホスト>'), (_user(), '<利用者>')):
        if name:
            s = re.sub(r'(?<![\w-])' + re.escape(name) + r'(?![\w-])', mark, s)
    if len(s) > _MAX:
        s = s[:_MAX] + '…'
    return s


def show(item, value):
    """実際に得た値を出す。go test の出力から、sdh の受領証に残る"""
    print(f'実際: {item}={text(value)}', flush=True)


def eq(item, got, want):
    """実際の値を出してから、期待する値と同じかを見る"""
    show(item, got)
    if got != want:
        raise AssertionError(f'{item}: {text(got)}（期待: {text(want)}）')


def ok(item, got, cond):
    """実際の値を出してから、条件に合うかを見る"""
    show(item, got)
    if not cond:
        raise AssertionError(f'{item}: 条件に合わない: {text(got)}')


def has(item, screen, *words):
    """画面や出力に、文がすべて出ているかを見る。実際の値には、その文を含む行を出す"""
    lines = re.split(r'[\r\n]+', screen)
    shown = set()
    for word in words:
        bare = word.strip('\r\n')
        found = [x for x in lines if x == bare] or [x for x in lines if bare in x] or [screen[-_MAX:]]
        if found[0] not in shown:
            show(item, found[0])
            shown.add(found[0])
        if word not in screen:
            raise AssertionError(f'{item}: 「{word}」が無い: {screen[-1500:]!r}')


def wait(cond, timeout=10, what='条件'):
    """cond() が真になるまで待ち、その値を返す"""
    end = time.time() + timeout
    while time.time() < end:
        value = cond()
        if value:
            return value
        time.sleep(0.02)
    raise AssertionError(f'{timeout} 秒待っても合わない: {what() if callable(what) else what}')


def write(path, data=''):
    with open(path, 'wb') as f:
        f.write(data if isinstance(data, bytes) else data.encode())


def read(path):
    with open(path, 'rb') as f:
        return f.read()


# ---------------------------------------------------------------- 通信の枠（版 3）
# ヘッダーの長さ（4 バイト）、データの長さ（4 バイト）、ヘッダーの JSON、データ

def frame(header, data=b''):
    head = header if isinstance(header, bytes) else json.dumps(header).encode()
    return struct.pack('>II', len(head), len(data)) + head + data


def read_exact(conn, size):
    buf = b''
    while len(buf) < size:
        chunk = conn.recv(size - len(buf))
        if not chunk:
            raise EOFError
        buf += chunk
    return buf


def read_frame(conn):
    """枠を 1 つ読み、(ヘッダー, データ) を返す。閉じていれば EOFError"""
    head, data = struct.unpack('>II', read_exact(conn, 8))
    return json.loads(read_exact(conn, head)), read_exact(conn, data)


def hello(version=3, **more):
    """発信（probe=True なら問い合わせ）の枠のヘッダー"""
    return {'t': 'hello', 'hello': dict(version=version, host='fh', user='fu', cwd='/fc', os='linux', **more)}


# ---------------------------------------------------------------- プロセス

def base_env(**more):
    """naisen に渡す環境変数。動かす人の設定（NAISEN_*・container など）は渡さない。値が None なら消す"""
    env = {
        'PATH': '/usr/local/bin:/usr/bin:/bin',
        'LANG': 'C.UTF-8',
        'TMPDIR': ROOT,
        'NAISEN_AC_ROOT': ROOT,
        'GOCOVERDIR': os.environ.get('GOCOVERDIR'),  # test/acceptance/coverage.sh が決める
        **more,
    }
    return {k: v for k, v in env.items() if v is not None}


def processes(word=''):
    """この受入基準が動かしたプロセスのうち、コマンドラインに word を含むものを (PID, コマンドライン) で返す。

    相手側で動いたコマンドも、環境変数 NAISEN_AC_ROOT を引き継ぐので見つかる。
    """
    found = []
    mark = f'NAISEN_AC_ROOT={ROOT}'.encode()
    for pid in os.listdir('/proc'):
        if not pid.isdigit() or int(pid) in (os.getpid(), os.getppid()):
            continue
        try:
            if mark not in read(f'/proc/{pid}/environ').split(b'\0'):
                continue
            if read(f'/proc/{pid}/stat').rsplit(b')', 1)[1].split()[0] == b'Z':
                continue
            args = read(f'/proc/{pid}/cmdline').split(b'\0')
        except OSError:
            continue
        line = b' '.join(args).decode('utf8', 'replace').strip()
        if word in line:
            found.append((int(pid), line))
    return found


def commands(word):
    """相手側で動いているコマンドのうち、word を含むもの。

    頼む側の naisen run も同じ文を引数に持つので、渡された naisen を動かしているものは除く（置き場所や名前によらない）。
    """
    return [line for _, line in processes(word) if not any(line == b or line.startswith(b + ' ') for b in BINARIES)]


def cleanup():
    """この受入基準が動かしたプロセスを、残っていればすべて止める"""
    for _ in range(20):
        left = processes()
        if not left:
            return
        for pid, _ in left:
            try:
                os.kill(pid, signal.SIGKILL)
            except OSError:
                pass
        time.sleep(0.05)
