#!/usr/bin/env python3
"""受入基準を ID で選んで動かす。使い方は README.md。

  run.py AC-0004-01 AC-0007-04-WIRE   選んだものだけ
  run.py AC-0004                      FEAT-0004 の全部
  run.py --list                       ID の一覧

終了コード: すべて合えば 0、合わないものがあれば 1、使い方の誤りは 2、確かめられないものがあれば 77。
"""

import argparse
import concurrent.futures
import fcntl
import importlib
import os
import re
import shutil
import signal
import socket
import struct
import subprocess
import sys
import tempfile
import traceback

sys.dont_write_bytecode = True

SKIP = 77
TIMEOUT = 180  # 1 件の時間の上限（秒）
MODULES = [
    'calls.feat0001', 'calls.feat0002', 'calls.feat0003', 'calls.feat0008',
    'work.feat0004', 'work.feat0005', 'work.feat0006', 'work.feat0007', 'work.feat0009', 'work.feat0010',
]


def collect():
    """ac_0001_01 の形の名前の関数を集め、受入基準の ID で引けるようにする"""
    tests = {}
    for name in MODULES:
        for key, func in vars(importlib.import_module(name)).items():
            if re.fullmatch(r'ac_\d{4}_\d\d', key):
                test_id = key.upper().replace('_', '-')
                if test_id in tests and tests[test_id] is not func:
                    sys.exit(f'{test_id} が 2 つある')
                tests[test_id] = func
    return tests


def select(tests, wanted):
    ids = set()
    for want in wanted or ['AC-']:
        want = re.sub(r'^(AC-\d{4}-\d\d)-\w+$', r'\1', want)
        hit = [i for i in tests if i == want or i.startswith(want + '-') or want == 'AC-']
        if not hit:
            print(f'{want} に当てはまる受入基準がありません', file=sys.stderr)
            sys.exit(2)
        ids.update(hit)
    return sorted(ids)


# ---------------------------------------------------------------- 1 件を動かす
#
# 1. launch   作業場所を作り、名前空間（ネットワーク・マウント）の中で 2 を動かす
# 2. enter    名前空間を整え、元の利用者に戻って 3 を動かす
# 3. inside   受入基準の関数を呼ぶ
#
# ネットワークの名前空間を分けるので、番号（TCP・UDP のポート）はほかの受入基準や、このマシンで動いている naisen とぶつからない。

CHILDREN = []


def stop(*_):
    """途中で止められたとき、動かしているものにも片付けさせる"""
    for p in CHILDREN:
        if p.poll() is None:
            p.terminate()
    sys.exit(1)


def launch(test_id):
    base = os.environ.get('NAISEN_AC_DIR')
    if base:
        os.makedirs(base, exist_ok=True)
    root = tempfile.mkdtemp(prefix='ac-', dir=base)
    env = {**os.environ, 'NAISEN_AC_ROOT': root, 'PYTHONDONTWRITEBYTECODE': '1'}
    script = os.path.abspath(__file__)
    argv = ['unshare', '-rnm', sys.executable, script, '--enter', test_id, str(os.getuid()), str(os.getgid())]
    try:
        p = subprocess.Popen(argv, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        CHILDREN.append(p)
        try:
            out, _ = p.communicate(timeout=TIMEOUT)
            return p.returncode, out.decode('utf8', 'replace')
        except subprocess.TimeoutExpired:
            p.terminate()  # 3 が受け取り、動かしたものを片付けて終わる
            out, _ = p.communicate()
            return 1, out.decode('utf8', 'replace') + f'{TIMEOUT} 秒たっても終わらないので止めた\n'
    finally:
        shutil.rmtree(root, ignore_errors=True)


def enter(test_id, uid, gid):
    root = os.environ['NAISEN_AC_ROOT']
    # ループバックを使えるようにする（SIOCSIFFLAGS で IFF_UP | IFF_RUNNING）
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as s:
        fcntl.ioctl(s, 0x8914, struct.pack('16sh14x', b'lo', 0x1 | 0x40))
    # コンテナの中と判定される目印（/run/.containerenv）を隠し、名前の解決を空の hosts だけにする
    subprocess.run(['mount', '-t', 'tmpfs', 'tmpfs', '/run'], check=True)
    for path, content in (('/etc/hosts', '127.0.0.1 localhost\n'), ('/etc/resolv.conf', 'nameserver 127.0.0.1\n')):
        source = os.path.join(root, os.path.basename(path))
        with open(source, 'w') as f:
            f.write(content)
        # /etc/resolv.conf は /run の下へのリンクのことがあり、そのときは /run を隠した時点で無くなっている
        if os.path.exists(path):
            subprocess.run(['mount', '--bind', source, path], check=True)
    # 名前空間の中の root のままだと、権限の確かめ（書き込めないディレクトリなど）が成り立たないので、元の利用者に戻る
    os.execvp('unshare', ['unshare', '-U', f'--map-user={uid}', f'--map-group={gid}',
                          sys.executable, os.path.abspath(__file__), '--inside', test_id])


def inside(test_id):
    import common
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))
    code = 0
    try:
        collect()[test_id]()
    except common.Skip as e:
        print(f'省略: {e}')
        code = SKIP
    except BaseException as e:
        print(f'{type(e).__name__}: {e}')
        here = os.path.dirname(os.path.abspath(__file__))
        for f in traceback.extract_tb(e.__traceback__):
            if f.filename.startswith(here + os.sep):
                print(f'  {os.path.relpath(f.filename, here)}:{f.lineno} {f.line}')
        code = 1
    finally:
        common.cleanup()
    sys.stdout.flush()
    os._exit(code)  # 読み続けているスレッドを待たない


def main():
    if len(sys.argv) > 2 and sys.argv[1] == '--enter':
        return enter(*sys.argv[2:])
    if len(sys.argv) > 2 and sys.argv[1] == '--inside':
        return inside(sys.argv[2])

    parser = argparse.ArgumentParser(description='受入基準を ID で選んで動かす')
    parser.add_argument('ids', nargs='*', help='受入基準の ID（AC-0004-01）か機能（AC-0004）。省けば全部')
    parser.add_argument('-n', type=int, default=1, help='くり返す回数')
    parser.add_argument('-j', type=int, default=4, help='同時に動かす数')
    parser.add_argument('--list', action='store_true', help='ID の一覧を出す')
    args = parser.parse_args()

    ids = select(collect(), args.ids)
    if args.list:
        print('\n'.join(ids))
        return 0
    if not os.environ.get('NAISEN_BIN'):
        print('確かめる naisen の場所を、環境変数 NAISEN_BIN で渡してください', file=sys.stderr)
        return 2
    signal.signal(signal.SIGTERM, stop)
    codes = []
    with concurrent.futures.ThreadPoolExecutor(args.j) as pool:
        runs = [(i, pool.submit(launch, i)) for i in ids for _ in range(args.n)]
        for test_id, future in runs:
            code, out = future.result()
            codes.append(code)
            print({0: '合う', SKIP: '省略'}.get(code, '違う'), test_id)
            print(out, end='', flush=True)
    if len(codes) > 1:
        print(f'{len(codes)} 回のうち、違う {sum(c not in (0, SKIP) for c in codes)}、省略 {codes.count(SKIP)}')
    if any(c not in (0, SKIP) for c in codes):
        return 1
    return SKIP if SKIP in codes else 0


if __name__ == '__main__':
    sys.exit(main())
