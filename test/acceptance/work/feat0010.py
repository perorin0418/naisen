"""FEAT-0010-UPDATE naisen を更新する

版を埋め込んだ naisen は、環境変数 NAISEN_BIN_V1_2_3 などで受け取る。取得元は、その場で立てた HTTP のサーバー（NAISEN_RELEASE_URL）。
"""

import hashlib
import http.server
import io
import itertools
import os
import platform
import shutil
import signal
import subprocess
import tarfile
import threading
import time
import zipfile

import common
from common import BIN, ROOT, Skip, eq, has, need, ok, show, wait

ARCH = {'x86_64': 'amd64', 'aarch64': 'arm64'}.get(platform.machine(), platform.machine())
_installs = itertools.count(1)


def binary(version):
    """版 version を埋め込んだ naisen。'devel' は版を埋め込んでいないもの（確かめる naisen そのもの）"""
    return BIN if version == 'devel' else need('NAISEN_BIN_V' + version.replace('.', '_'))


def sha256(data):
    return hashlib.sha256(data).hexdigest()


class Source:
    """取得元。files は URL のパスと中身。

    redirect=True なら /download/ への要求を転送（302）する。stall で終わるパスへの要求には答えない。
    """

    def __init__(self, files, redirect=False, stall=None):
        self.requests = []
        self.release = threading.Event()  # 待たせている要求を終わらせる
        source = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                source.requests.append(self.path)
                if stall and self.path.endswith(stall):
                    source.release.wait(20)
                    return
                if redirect and self.path.startswith('/download/'):
                    self.send_response(302)
                    self.send_header('Location', '/real' + self.path)
                    self.end_headers()
                    return
                data = files.get(self.path.removeprefix('/real'))
                if data is None:
                    self.send_error(404)
                    return
                self.send_response(200)
                self.send_header('Content-Length', str(len(data)))
                self.end_headers()
                self.wfile.write(data)

        server = http.server.ThreadingHTTPServer(('127.0.0.1', 0), Handler)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.url = f'http://127.0.0.1:{server.server_port}'


def release(version, corrupt=False, bad_sum=False):
    """版 version を最新版とする取得元のファイル。checksums.txt の SHA-256 を、合わないものか読めないものにもできる"""
    name = f'naisen_{version}_linux_{ARCH}.tar.gz'
    archive = io.BytesIO()
    with tarfile.open(fileobj=archive, mode='w:gz', compresslevel=1) as t:
        t.add(binary(version), f'naisen_{version}_linux_{ARCH}/naisen')
    data = archive.getvalue()
    digest = sha256(data)
    if bad_sum:
        digest = 'zz' + digest[2:]
    if corrupt:
        digest = sha256(data + b'x')  # 書庫は開ける。合わないのは SHA-256 だけ
    checksums = f'{digest}  {name}\n'.encode()
    if bad_sum:
        checksums += f'{sha256(data)}  {name}\n'.encode()  # 読めない行を飛ばすと、この行で更新できてしまう
    return {
        '/latest/download/checksums.txt': checksums,
        f'/download/v{version}/checksums.txt': checksums,
        f'/download/v{version}/{name}': data,
    }


class Install:
    """版 version の naisen を置いたディレクトリ bin。取得元は source（None なら、つながらないところ）"""

    def __init__(self, version, source=None):
        self.dir = f'{ROOT}/install{next(_installs)}'
        self.bin = self.dir + '/bin'
        self.exe = self.bin + '/naisen'
        os.makedirs(self.bin)
        os.makedirs(self.dir + '/home')
        shutil.copy(binary(version), self.exe)
        self.env = common.base_env(HOME=self.dir + '/home', NAISEN_SOCK_DIR=self.dir + '/sock', NO_PROXY='*',
                                   NAISEN_RELEASE_URL=source.url if source else 'http://127.0.0.1:1')
        self.original = sha256(common.read(self.exe))

    def update(self, *args, exe=None):
        r = subprocess.run([exe or self.exe, 'self-update', *args], env=self.env, stdin=subprocess.DEVNULL,
                           capture_output=True, text=True, timeout=60)
        r.code = r.returncode
        return r

    def version(self):
        return subprocess.run([self.exe, 'version'], env=self.env, stdin=subprocess.DEVNULL,
                              capture_output=True, text=True, timeout=60).stdout.strip()

    def unchanged(self):
        return sha256(common.read(self.exe)) == self.original


def ac_0010_01():
    for latest, want in (('1.2.3', 0), ('1.2.4', 1), ('1.2.2', 0)):
        install = Install('1.2.3', Source(release(latest)))
        r = install.update('--check')
        show(f'標準出力（最新版 v{latest}）', r.stdout)
        eq(f'終了コード（最新版 v{latest}）', r.code, want)
        eq(f'実行ファイルが変わらない（最新版 v{latest}）', install.unchanged(), True)


def ac_0010_02():
    install = Install('devel', Source(release('1.2.3')))
    eq('前の naisen version', install.version(), 'naisen (devel)')
    eq('--check の終了コード', install.update('--check').code, 1)
    eq('--check で実行ファイルが変わらない', install.unchanged(), True)
    eq('self-update の終了コード', install.update().code, 0)
    eq('後の naisen version', install.version(), 'naisen v1.2.3')


def ac_0010_03():
    r = Install('1.2.3', Source({})).update('--check')
    has('標準エラー出力', r.stderr, '最新版のリリースを取れません')
    eq('標準出力', r.stdout, '')
    eq('終了コード', r.code, 1)


def ac_0010_04():
    # 配布ファイルを取りに来ないことを見るので、checksums.txt だけを置く
    name = f'naisen_1.2.10_linux_{ARCH}.tar.gz'
    source = Source({'/latest/download/checksums.txt': f'{"0" * 64}  {name}\n'.encode()})
    r = Install('1.2.9', source).update('--check')
    has('標準出力', r.stdout, 'v1.2.10 に更新できます')
    eq('終了コード', r.code, 1)
    eq('取得元に来た要求', source.requests, ['/latest/download/checksums.txt'])


def ac_0010_05():
    source = Source(release('1.2.4'), redirect=True)
    install = Install('1.2.3', source)
    link = install.dir + '/n'
    os.symlink('bin/naisen', link)
    r = install.update(exe=link)
    show('標準エラー出力', r.stderr)
    show('取得元に来た要求', source.requests)
    eq('終了コード', r.code, 0)
    eq('リンク n のリンク先', os.readlink(link), 'bin/naisen')
    eq('naisen version', install.version(), 'naisen v1.2.4')
    mode = os.stat(install.exe).st_mode & 0o777
    ok('権限', oct(mode), mode & 0o111 == 0o111)


def ac_0010_06():
    for name, broken, why in (('中身が合わない', {'corrupt': True}, 'SHA-256 が checksums.txt と合いません'),
                              ('SHA-256 が読めない', {'bad_sum': True}, 'の行が読めません')):
        install = Install('1.2.3', Source(release('1.2.4', **broken)))
        r = install.update()
        has(f'標準エラー出力（{name}）', r.stderr, why)
        eq(f'終了コード（{name}）', r.code, 1)
        eq(f'実行ファイルが変わらない（{name}）', install.unchanged(), True)
        eq(f'bin の中身（{name}）', os.listdir(install.bin), ['naisen'])


def ac_0010_07():
    if os.geteuid() == 0:
        raise Skip('root には、書き込めないディレクトリが無い')
    install = Install('1.2.3', Source(release('1.2.4')))
    os.chmod(install.bin, 0o555)
    try:
        r = install.update()
        has('標準エラー出力', r.stderr, '書き込める権限')
        eq('終了コード', r.code, 1)
        eq('実行ファイルが変わらない', install.unchanged(), True)
        eq('bin の中身', os.listdir(install.bin), ['naisen'])
    finally:
        os.chmod(install.bin, 0o755)


def ac_0010_08():
    # gaps は、2 回目の SIGINT までの秒数
    for name, gaps, allowed in (('SIGINT を 1 回', (), (1,)), ('SIGINT を続けて 2 回', (0,), (1, 130)),
                                ('SIGINT を 0.05 秒空けて 2 回', (0.05,), (1, 130))):
        source = Source(release('1.2.4'), stall='.tar.gz')
        install = Install('1.2.3', source)
        update = subprocess.Popen([install.exe, 'self-update'], env=install.env, stdin=subprocess.DEVNULL,
                                  stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        wait(lambda: any(x.endswith('.tar.gz') for x in source.requests), 10, '配布ファイルの要求')
        time.sleep(0.1)
        update.send_signal(signal.SIGINT)
        for gap in gaps:
            time.sleep(gap)
            update.send_signal(signal.SIGINT)
        code = update.wait(5)
        ok(f'終了コード（{name}）', code, code in allowed)
        eq(f'実行ファイルが変わらない（{name}）', install.unchanged(), True)
        eq(f'bin の中身（{name}）', os.listdir(install.bin), ['naisen'])
        source.release.set()


def ac_0010_09():
    install = Install('1.2.3', Source(release('1.2.3')))
    # 同じ版に置き換わったことが分かるように、後ろに印を付けておく
    with open(install.exe, 'ab') as f:
        f.write(b'MARK')
    install.original = sha256(common.read(install.exe))
    for args, unchanged in (([], True), (['--version', '1.2.3'], True), (['-f'], False)):
        name = ' '.join(['self-update', *args])
        eq(f'{name} の終了コード', install.update(*args).code, 0)
        eq(f'{name} で実行ファイルが変わらない', install.unchanged(), unchanged)
    eq('最後の naisen version', install.version(), 'naisen v1.2.3')


def ac_0010_10():
    files = release('1.2.2')
    install = Install('1.2.3', Source(files))
    r = install.update()
    show('self-update の標準出力', r.stdout)
    eq('self-update の終了コード', r.code, 0)
    eq('self-update で実行ファイルが変わらない', install.unchanged(), True)
    eq('self-update --version 1.2.2 の終了コード', install.update('--version', '1.2.2').code, 0)
    eq('最後の naisen version', install.version(), 'naisen v1.2.2')


def ac_0010_11():
    dist = need('NAISEN_DIST_V9_9_9')
    files = {'/download/v9.9.9/' + name: common.read(f'{dist}/{name}') for name in os.listdir(dist)}
    files['/latest/download/checksums.txt'] = common.read(dist + '/checksums.txt')
    install = Install('1.2.3', Source(files))
    r = install.update()
    show('標準エラー出力', r.stderr)
    eq('終了コード', r.code, 0)
    eq('naisen version', install.version(), 'naisen v9.9.9')


def ac_0010_12():
    dist = need('NAISEN_DIST_V9_9_9')
    want = {}
    for system in ('linux', 'darwin', 'windows'):
        for arch in ('amd64', 'arm64'):
            want[f'naisen_9.9.9_{system}_{arch}' + ('.zip' if system == 'windows' else '.tar.gz')] = system
    eq('dist の中身', sorted(os.listdir(dist)), sorted([*want, 'checksums.txt']))
    sums = dict(reversed(line.split()) for line in common.read(dist + '/checksums.txt').decode().splitlines())
    eq('checksums.txt のファイルの数', len(sums), len(want))
    for name, system in want.items():
        file = f'{dist}/{name}'
        eq(f'{name} の SHA-256 が合う', sha256(common.read(file)) == sums[name], True)
        if system == 'windows':
            with zipfile.ZipFile(file) as z:
                names = [m.filename for m in z.infolist() if not m.is_dir()]
        else:
            with tarfile.open(file) as t:
                names = [m.name for m in t if m.isfile()]
        top = name.removesuffix('.zip').removesuffix('.tar.gz')
        exe = 'naisen.exe' if system == 'windows' else 'naisen'
        eq(f'{name} の中身', sorted(names), [f'{top}/README.md', f'{top}/{exe}'])


# ---------------------------------------------------------------- FEAT-0008-COMMANDS のうち、self-update に関わる 2 件

def ac_0008_24():
    install = Install('1.2.3')
    for arg in ('x', '--bad'):
        r = install.update(arg)
        show(f'naisen self-update {arg} の標準エラー出力の 1 行目', r.stderr.split('\n')[0])
        eq(f'naisen self-update {arg} の（終了コード, 標準出力）', (r.code, r.stdout), (2, ''))


def ac_0008_26():
    install = Install('1.2.3', Source(release('1.2.4')))
    phone = subprocess.Popen([BIN, '--auto', '--bind', '127.0.0.1', '--number', '33'], env=install.env,
                             stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    wait(lambda: os.path.exists(f'{install.dir}/sock/33.sock'), 10, '電話の起動')
    r = install.update()
    has('標準出力', r.stdout, '起動中の電話が 1 つあります')
    eq('終了コード', r.code, 0)
    eq('電話が動いている', phone.poll() is None, True)
    eq('naisen version', install.version(), 'naisen v1.2.4')
