# 受入基準のテスト

`spec/features` の受入基準（`AC-0001-01-NUMBER` のような ID の付いたもの）を、ビルドした `naisen` を実際に動かして確かめるスクリプトです。使うのは、ビルドした実行ファイルとコミット `7c1cc4a` だけで（AC-0008-22 だけは `README.md` と `SKILL.md` も読む）、ソースの置き場には頼らないので、コードを並べ替えても、同じスクリプトで前と後を比べられます。

## 動かし方

ふだんは `go test` から動かします。`cmd/naisen/acceptance_test.go` に、受入基準 1 件につきテスト関数が 1 つあります。

```sh
go test ./cmd/naisen                                # 全部
go test ./cmd/naisen -run TestAC_0004_09 -v         # 1 件だけ。実際に得た値も出す
go test ./cmd/naisen -run 'TestAC_0006_' -v         # FEAT-0006 の全部
```

`go test` が、今の作業ツリーと、ほかの版の `naisen` を一時ディレクトリにビルドして、スクリプトに渡します。初めて動かすときは、`scripts/build-release.sh` で 6 つの OS・CPU 用をビルドするので、数分かかります。

スクリプトだけを動かすこともできます。くり返して不安定なところを探すときに使います。

```sh
go build -buildvcs=false -o /tmp/naisen ./cmd/naisen
NAISEN_BIN=/tmp/naisen python3 test/acceptance/run.py -n 20 AC-0004-09
python3 test/acceptance/run.py --list               # ID の一覧
```

終了コードは、すべて合えば 0、合わないものがあれば 1、使い方の誤りは 2、この環境では確かめられないものがあれば 77 です。

## 要るもの

- Linux、`python3`（3.9 以上。標準ライブラリだけを使う）、`unshare` と `mount`（util-linux）
- 一般の利用者が名前空間を作れること。Ubuntu 24.04 以降では、`sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0` が要ります
- コミット `7c1cc4a`（並べ替える前のコード）。AC-0007-04・05 と AC-0009-05 で使います。浅い clone には無いので、`git fetch --unshallow` で取ります

足りないときは、理由を出して省きます（SKIP。合格にはしません）。

## 環境変数

`go test` で動かすときは、どれも要りません。決めておくと、`go test` はビルドせずにそれを使います（別の `naisen` に差し替えて確かめるとき）。

| 名前 | 中身 |
|---|---|
| `NAISEN_BIN` | 確かめる `naisen`（版を埋め込まずにビルドしたもの） |
| `NAISEN_BIN_7C1CC4A` | コミット `7c1cc4a` からビルドした `naisen` |
| `NAISEN_GUI_7C1CC4A` | コミット `7c1cc4a` の `cmd/naisen/gui.html` |
| `NAISEN_BIN_V1_2_2`・`_V1_2_3`・`_V1_2_4`・`_V1_2_9` | `-ldflags "-X main.version=v1.2.3"` のように、版を埋め込んだ `naisen` |
| `NAISEN_DIST_V9_9_9` | `scripts/build-release.sh v9.9.9` で作った `dist` |
| `NAISEN_AC_DIR` | 作業場所を作るディレクトリ。無ければ一時ディレクトリ（スクリプトだけを動かすとき） |

## 中身

- `run.py` — 入口。受入基準ごとに作業場所を作り、ネットワークとマウントの名前空間を分けて動かす。番号（ポート）が重ならないので、同時に動かせて、このマシンで動いている `naisen` にも影響しない
- `common.py` — 共通の部品（実際の値の出力、通信の枠、後片付け）
- `coverage.sh` — 全部のテストを動かして、カバレッジを `cover.out` に書く（別のプロセスとして動かす `naisen` の分も足す。シグナルで止めたプロセスの分は入らない）
- `calls/` — FEAT-0001・0002・0003・0008（電話・電話帳・できることの制限・コマンド）
- `work/` — FEAT-0004〜0007・0009・0010（実行・ファイル・転送・同時の仕事・画面・更新）と、AC-0008-24・26

次の受入基準は、部品の Go のテストで確かめるので、ここにはありません。

- AC-0004-18〜21（文字コードの変換）、AC-0005-12・18〜21（tar の展開）
- AC-0001-13（確認コードの桁）、AC-0003-12（Windows でのコマンド名の比べ方）

## 足し方

`calls/` か `work/` の `feat<番号>.py` に、`ac_0004_34` のような名前の関数を足し、`cmd/naisen/acceptance_test.go` に `TestAC_0004_34_<キーワード>` を足します。

受入基準の「結果」に書いた項目ごとに、`eq`・`ok`・`has`・`show`（`common.py`）で実際の値を出します。`実際: <項目>=<値>` の行になり、`go test -json` を読む sdh の受領証に残ります。動かすたびに変わる作業場所・ホスト名・利用者名は、`<作業場所>` などの印に置き換えます。
