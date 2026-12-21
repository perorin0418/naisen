---
format: sdh/detail@1
derives_from:
  - { id: STORY-0001, blob: e8fab14998515e398042c1c7c6458aa59055711a }
---
# 戦術設計（model）の詳細

## AI が決めたこと

### 今の版のふるまいとの関係

- 戦術設計の不変条件・方針は、今の版のコードのふるまい（コードを読んで洗い出した決まり。README と食い違うところはコードに合わせた）を残すことを基本にした。人の答え「今の機能をすべて残す」による。
- 今の版から変えたのは次の 4 つだけ（どれも理由を model.yaml に書いた）。
  - 確認コードの乱数が取れないとき、固定の 0000 を使わずに発信をやめる（INV-0105）。
  - 発信側も、応答の通信の版を確かめる（INV-0103）。
  - 一覧（send・get に伴う一覧）を「相手にできること」の表示に含める（INV-0207。人の答え）。
  - 制御ソケットのディレクトリが既にあって所有者だけになっていなければ、所有者だけに直す（POL-0703）。

### 集約と状態

- 内線は、待ち受けの内線（Line）と、発信の通話（OutgoingCall）に分けた。待ち受けは着信を待つ・呼び出す・通話する・また待つを繰り返すが、発信は 1 回の通話で終わるため、状態の移り変わりが違う。
- 実行（Execution）・受け渡し（Transfer）・中継（Relay）・流れ（StreamFlow）・更新（Update）は、1 回の依頼ごとの集約にした。どれも始まり→終わりの一方向で、終わりは terminal。
- 相手にできることの限り（AccessPolicy）は状態を持たない。起動のときに決まり、通話の間は変わらない。

### 値の規約

- 規約（convention）は文字として照合される。金額のような計算はできないので、通しの流れの計算（FLOW-THROUGH）は未観測のまま残る。終了コード・文字コード・時刻の帯などの約束は、受入基準のテストで確かめる。
- 操作口（console）には値オブジェクトを書いていない。操作口は上流の型をそのまま使う（conformist）ので、同じ名前の型を持たない。書くと、コードとの名前の照合（MODEL-CODE-NAME）が成り立たない。そのため、通しの流れの console 側の照合（FLOW-UNTRANSLATED・FLOW-PAIR）は未観測になる。console 側の約束（終了コードをそのまま返す、一覧の時刻を分までにする、など）は、機能仕様の受入基準のテストで確かめる。

### 法則・北極星

- 案件の法則は 3 つ（ドメイン層はプロセスとネットワークに触れない、application 層はプロセスを起動しない）。業務の決まりを、外の部品なしでテストできるようにするため。
- 入口（cmd/naisen）は操作口の presentation で、各コンテキストの application・infrastructure を組み立てる。操作口はすべてのコンテキストの下流なので、組み込みの CONTEXT-BOUNDARY（下流から上流への依存だけを認める）に当たらない。組み立てのための法則の例外は要らない。
- 北極星（polestars.yaml）は、まだ真似るべき新しいコードが無いので書かない。実装の最初の集約を書いた後に足す。

### 環境変数の置き場所

- NAISEN_HOST・NAISEN_BIND・KOYA_PROFILE・container は line の infrastructure、NAISEN_SHELL は remote-exec の infrastructure、NAISEN_LINE・NAISEN_SOCK_DIR・XDG_RUNTIME_DIR は console の infrastructure、NAISEN_RELEASE_URL は self-update の infrastructure が読む。ドメイン層は環境変数を読まない（値として受け取る）。

### gui の置き場所

- gui.html は操作口の presentation（internal/console/ui）に置き、Go の embed で持つ。Web サーバー・合言葉・ブラウザーの起動は操作口の infrastructure。こちら側の一覧・ドロップしたファイルの受け取り・zip は file-transfer の application を呼ぶ（INV-0409）。

## 次の工程に回したこと

- 機能仕様で、各不変条件・方針を受入基準にする。特に、条件の組み合わせが多い FLOW-0002（どの画面に何を出すか）は、組み合わせごとに受入基準を分ける。
- リリースのビルドスクリプトと self-update の名前の約束（INV-0801）、self-update --check の終了コード（INV-0804）を受入基準にする。
- Claude Code のプラグイン（SKILL.md）と README のコマンドの一致は、実装と検証で確かめて記録する。
