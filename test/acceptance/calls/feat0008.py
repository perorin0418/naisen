"""FEAT-0008-COMMANDS 端末と別の端末から使う

AC-0008-24・26（self-update に関わる 2 件）は work/feat0010.py にある。
"""

import functools
import os
import pwd
import re
import shlex
import stat
import time

import common
from common import REPO, ROOT, commands, eq, has, ok, read, show, wait, write
from calls.lib import Phone, call, listen, naisen, path

PROMPT = 'naisen(1)> '


def two_calls():
    """番号 40 と 41 の電話が、別の相手（作業ディレクトリ p40・p41）と通話している"""
    for number, sock in (('40', 'c1'), ('41', 'c2')):
        listen('--auto', '--number', number)
        call(number, sock=sock, cwd=path('p' + number))


def mode(p):
    return oct(stat.S_IMODE(os.stat(p).st_mode))


def prompt(*args, number='1'):
    """--auto の内線（作業ディレクトリ srv<番号>）に端末からかけ、対話プロンプトを出す"""
    line = listen('--auto', *args, cwd=path('srv' + number))
    caller = call(number, sock='c' + number, tty=True, cwd=path('cli'))
    caller.wait(PROMPT)
    return line, caller


def enter(caller, command, word):
    """対話プロンプトに 1 行を入力し、word が出て次のプロンプトが出るまでの画面を返す"""
    mark = caller.mark()
    caller.type(command + '\n')
    caller.wait(word, mark=mark)
    screen = caller.wait(PROMPT, mark=mark)
    has(f'{command} の後の画面', screen, word)
    return screen


def ac_0008_01():
    two_calls()
    eq('run --line 40 pwd の標準出力', naisen('run', '--line', '40', 'pwd').out, path('p40') + '\n')
    eq('NAISEN_LINE=41 の run pwd の標準出力', naisen('run', 'pwd', env={'NAISEN_LINE': '41'}).out, path('p41') + '\n')


def ac_0008_02():
    two_calls()
    for name, r in (('run true', naisen('run', 'true')),
                    ('NAISEN_LINE=41 の run --line 0 true',
                     naisen('run', '--line', '0', 'true', env={'NAISEN_LINE': '41'}))):
        has(f'{name} の標準エラー出力', r.err, '--line 番号 で選んでください')
        eq(f'{name} の終了コード', r.code, 255)


def ac_0008_03():
    listen('--auto', '--number', '40')
    write(path('cwd') + '/a.txt', 'x' * 300000)
    for args, want in ((['send', '--line', '40', 'a.txt'], 1), (['send', '--line', '41', 'a.txt'], 255),
                       (['send', 'a.txt'], 255), (['hangup', '--line', '40'], 1), (['hangup'], 255)):
        eq(f'naisen {" ".join(args)} の終了コード', naisen(*args).code, want)


def ac_0008_04():
    directory = ROOT + '/S'
    line = listen('--auto', '--number', '40', sock='S')
    eq('S の権限', mode(directory), '0o700')
    eq('S/40.sock の権限', mode(directory + '/40.sock'), '0o600')
    line.signal(2)
    eq('終了コード', line.exit_code(), 0)
    eq('終わった後の S の中身', os.listdir(directory), [])


def ac_0008_05():
    os.chmod(path('S'), 0o755)
    listen('--auto', sock='S')
    eq('S の権限', mode(path('S')), '0o755')


def ac_0008_06():
    runtime = path('R')
    listen('--auto', '--number', '40', env={'NAISEN_SOCK_DIR': None, 'XDG_RUNTIME_DIR': runtime})
    user = re.sub('[^A-Za-z0-9._-]', '_', pwd.getpwuid(os.getuid()).pw_name)
    eq('R の中身', os.listdir(runtime), [f'naisen-{user}'])
    eq(f'R/naisen-{user} の中身', os.listdir(f'{runtime}/naisen-{user}'), ['40.sock'])


def ac_0008_07():
    line = listen('--auto', '--number', '40')
    line.signal(9)
    line.exit_code()
    eq('残っているソケットのファイル', os.listdir(ROOT + '/s1'), ['40.sock'])
    has('もう一度起動した内線の画面', listen('--auto', '--number', '40').screen, 'あなたの番号は 40 です')


def ac_0008_08():
    listen('--auto', '--number', '40', cwd=path('w40'))
    listen('--auto', '--number', '41')
    call('40', cwd=path('cl'))
    waiting = '番号 41（待ち受け、通話していない）\n'
    r = naisen('status')
    has('naisen status', r.out, '番号 40: 通話中', '相手: ', '相手の作業ディレクトリ: ' + path('cl'),
        '自分の作業ディレクトリ: ' + path('w40'), '相手がこちらでできること: 何でも（run・send・get・ls・forward）',
        'こちらが相手でできること: 何でも（run・send・get・ls・forward）', waiting)
    eq('naisen status の終了コード', r.code, 0)
    for name, r in (('status --line 41', naisen('status', '--line', '41')),
                    ('NAISEN_LINE=41 の status', naisen('status', env={'NAISEN_LINE': '41'}))):
        eq(f'{name} の（終了コード, 標準出力）', (r.code, r.out), (0, waiting))


def ac_0008_09():
    r = naisen('status')
    eq('標準出力', r.out, 'このマシンで動いている naisen はありません\n')
    eq('終了コード', r.code, 1)


def ac_0008_10():
    listen('--auto', '--number', '40')
    r = naisen('status', '--line', '41')
    eq('標準出力', r.out, '')
    ok('標準エラー出力', r.err, r.err != '')
    eq('終了コード', r.code, 1)


def ac_0008_11():
    _, caller = prompt()
    enter(caller, 'run echo hi', '\nhi\r\n')
    enter(caller, 'run exit 3', '（終了コード 3）')
    screen = enter(caller, 'run -C / pwd', '（終了コード')
    # 対話プロンプトの run はフラグを取らないので、相手側のシェルが「-C」を実行しようとして誤りになる
    ok('シェルの誤りの後に 0 でない終了コードが出ている', screen,
       re.search(r'\r\n(.+)\r\n（終了コード [1-9]\d*）', screen, re.S))
    enter(caller, 'nope', '知らないコマンドです')


def ac_0008_12():
    _, caller = prompt()
    for content, command in (('1', "send 'a b.txt'"), ('2', 'send -f "a b.txt"')):
        write(path('cli') + '/a b.txt', content)
        enter(caller, command, '送りました')
        eq(f'{command} の後の相手側の「a b.txt」', read(path('srv1') + '/a b.txt'), content.encode())
    enter(caller, 'ls', 'a b.txt')


def ac_0008_13():
    line, caller = prompt()
    mark = caller.mark()
    caller.type(b'\x03')
    caller.wait('電話を切るには bye', mark=mark)
    has('1 回目の Ctrl-C の後の画面', caller.wait(PROMPT, mark=mark), '電話を切るには bye')
    mark = caller.mark()
    caller.type('run sleep 60\n')
    line.wait('相手が実行: sleep 60')
    wait(lambda: commands('sleep 60'), 5, 'sleep が動く')
    show('Ctrl-C の前に相手側で動いているもの', commands('sleep 60'))
    time.sleep(0.3)
    caller.type(b'\x03')
    caller.wait(PROMPT, mark=mark)
    eq('2 回目の Ctrl-C の後に相手側で動いているもの', commands('sleep 60'), [])
    enter(caller, 'run echo hi', '\nhi\r\n')


def ac_0008_14():
    phones = [(*prompt(number=str(i)), word) for i, word in enumerate(('bye', 'exit', 'quit', 'hangup'), 1)]
    for line, caller, word in phones:
        caller.type(word + '\n')
        eq(f'{word} の後の終了コード', caller.exit_code(), 0)
        has(f'{word} の後の発信側の画面', caller.screen, 'naisen: 電話を切りました')
        has(f'{word} の後の着信側の画面', line.wait('相手が電話を切りました'), '相手が電話を切りました')


def ac_0008_15():
    _, caller = prompt('--allow', 'get')
    screen = enter(caller, 'run true', 'naisen: 相手は run を許していません')
    eq('「（終了コード」が出ている', '（終了コード' in screen, False)


def ac_0008_16():
    listen('--auto')
    caller = Phone('call', '1', sock='c1', tty=True, split=True)
    caller.wait(PROMPT)
    enter(caller, "send 'a", '引用符が閉じていません')
    enter(caller, 'status', '通話中（')
    enter(caller, 'help', '対話プロンプトのコマンド:')
    eq('標準出力', caller.out, b'')


def ac_0008_17():
    _, caller = prompt()
    eq('着信側の naisen hangup の終了コード', naisen('hangup').code, 0)
    eq('発信側の終了コード', caller.exit_code(3), 0)


def ac_0008_18():
    listen('--auto')
    caller = call()
    eq('naisen run echo ok の標準出力', naisen('run', 'echo', 'ok', sock='c1').out, 'ok\n')
    caller.signal(2)
    eq('naisen call の終了コード', caller.exit_code(), 0)
    show('naisen call の画面', caller.screen[-60:])
    # シェルの & で動かすと、SIGINT を無視する設定で起動される。それでも SIGINT で切れる
    time.sleep(0.2)
    exe = shlex.quote(common.BIN)
    script = (f'{exe} call < /dev/null & p=$!; sleep 1; {exe} run echo ok; '
              'kill -INT $p; wait $p; echo rc=$?')
    shell = Phone(argv=['sh', '-c', script], sock='c1')
    shell.exit_code(15)
    eq('シェルの & で動かしたときの標準出力', shell.out, b'ok\nrc=0\n')


def ac_0008_19():
    for args in (['version'], ['--version'], ['help'], ['-h'], ['help', 'run'], ['help', 'nope']):
        r = naisen(*args)
        name = 'naisen ' + ' '.join(args)
        ok(f'{name} の標準出力の 1 行目', r.out.split('\n')[0], r.out != '')
        eq(f'{name} の（終了コード, 標準エラー出力）', (r.code, r.err), (0, ''))


def ac_0008_20():
    r = naisen('run', '-h')
    ok('run -h の標準出力の 1 行目', r.out.split('\n')[0], r.out.startswith('使い方: naisen run'))
    eq('run -h の（終了コード, 標準エラー出力）', (r.code, r.err), (2, ''))
    r = naisen('listen', '-h')
    eq('listen -h の（終了コード, 標準出力）', (r.code, r.out), (2, ''))


def ac_0008_21():
    line = listen('--auto')
    call('1')
    naisen('run', 'true', sock='c1')
    line.wait('← 相手が実行: true')
    notices = [x for x in line.screen.split('\n') if 'naisen: ' in x or '← ' in x]
    ok('内線の知らせの行の先頭の字', [x[:1] for x in notices],
       len(notices) > 4 and all(x.startswith('\r') for x in notices))
    r = naisen('run', 'true', sock='none')
    ok('電話が無いときの誤り', r.err, r.err.startswith('naisen: ') and '\r' not in r.err)


def documented_commands():
    """README.md と SKILL.md の、コードの囲みの中の naisen のコマンドを (ファイル, 行番号, 引数の並び) で返す"""
    for name in ('README.md', 'skills/naisen/SKILL.md'):
        in_block = False
        for number, line in enumerate(read(f'{REPO}/{name}').decode().splitlines(), 1):
            if line.lstrip().startswith('```'):
                in_block = not in_block
            elif in_block:
                for m in re.finditer(r'(?:^|[\s$|(])naisen(?= |$)([^|&>#]*)', line.split('#')[0]):
                    yield name, number, m[1].split()


def ac_0008_22():
    takes_value = ('--line', '-C', '--bind', '--number', '--allow', '--allow-cmd', '--version', '--dir')
    help_text = functools.lru_cache(None)(lambda *args: naisen('help', *args).out)

    def listed(flag, screen):
        return re.search(r'(?<![\w-])' + re.escape(flag) + r'(?![\w-])', screen)

    subcommands = set(re.findall(r'^  naisen ([a-z][a-z-]*)', help_text(), re.M))
    count, seen, missing = 0, set(), []
    for name, number, words in documented_commands():
        count += 1
        sub = words.pop(0) if words and re.fullmatch('[a-z][a-z-]*', words[0]) else None
        if sub:
            seen.add(sub)
            if sub not in subcommands:
                missing.append((name, number, sub))
        is_value = False
        for word in words:
            flag = word.strip('[]…')
            if flag == '--':
                break
            if flag.startswith('-'):
                seen.add(flag)
                if not (listed(flag, help_text()) or listed(flag, help_text(sub or 'listen'))):
                    missing.append((name, number, sub, flag))
                is_value = flag in takes_value
            elif is_value:
                is_value = word.startswith("'") and not word.endswith("'")
            elif sub == 'run' and not word.startswith('['):
                break  # ここから後ろは相手側で動かすコマンドで、そのフラグは naisen のものではない
    ok('見つけたコマンドの数', count, count > 40)
    show('見つけたサブコマンドとフラグ', ' '.join(sorted(seen)))
    eq('ヘルプに載っていないもの', missing, [])


def ac_0008_23():
    for sub in ('send', 'get', 'ls', 'hangup', 'call', 'list', 'status', 'gui', 'forward', 'self-update', 'listen'):
        eq(f'naisen {sub} --bad の終了コード', naisen(sub, '--bad').code, 2)
    for args in (['send', 'a', 'b', 'c'], ['get', 'a', 'b', 'c'], ['ls', 'a', 'b']):
        eq(f'naisen {" ".join(args)} の終了コード', naisen(*args).code, 2)


def ac_0008_25():
    line = listen('--auto')
    caller = call('1')
    eq('naisen status x の終了コード', naisen('status', 'x').code, 0)
    eq('naisen hangup x y の終了コード', naisen('hangup', 'x', 'y').code, 0)
    eq('発信側の終了コード', caller.exit_code(), 0)
    has('着信側の画面', line.wait('電話を切りました'), 'naisen: 電話を切りました')
