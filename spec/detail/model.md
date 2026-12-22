---
format: sdh/detail@1
derives_from:
  - { id: STORY-0001, blob: a711e137d4485fe51f167949e7b053ca1a18a209 }
---
# 戦術設計（model）の詳細

## AI が決めたこと

### 言葉の書き分け

- 通話の役割は「発信側・着信側」、依頼の役割は「頼む側・受ける側」と書き分けた（どちらの内線も、両方の依頼の役割になりうる）。通信路では「流れを始めた側・流れを受けた側」「データの送り手・受け手」「依頼の種類ごとの処理先」と書き分けた。
- Execution・Transfer・Relay は、受ける側の 1 回の依頼の集約（Transfer の completed は、send なら置き終えた、get なら渡し終えたこと）。
- モデルの中だけの名前（集約・値オブジェクト）と、用語集の言葉の対応：
  - Line＝待ち受けの内線、OutgoingCall＝発信の内線の 1 回の通話（用語集の「内線」はこの両方）。LineState の「話し中」は Line の ringing と in_call の両方（電話帳では呼び出し中も話し中と答える）。
  - Execution＝1 回の run の実行、Transfer＝1 回の send・get、DirectoryListing＝1 回の一覧、Relay＝転送の接続 1 つの中継、StreamFlow＝通信路の流れ 1 つの始まりから終わりまで（Stream はその流れの形、StreamID はその番号）、Update＝1 回の self-update（用語集の SelfUpdate）、AccessPolicy＝起動のときに決まる相手にできることの限り。
  - HandshakeFrame（最初の取り交わしの枠）と Frame（通信路の枠）は、今は同じ形。版で変えてよいのは、通話が始まった後の Frame の種類と項目で、HandshakeFrame は変えないので（ADR-0001・INV-0108）、名前を分けた。
  - NumberReservation＝番号の確保の口（line が決め、console の制御ソケットが中身を入れる）。
  - FileTree＝送る中身のまとまり（tar）、TransferStats＝件数と大きさ、ShellCommand＝実行するコマンドライン、AssetName・Checksum＝リリースのファイルの名前と確かめの値。
- 用語集にはこれらを足していない。業務の言葉ではなく、モデルの中だけの名前なので、対応をここに書いた。

### 今の版のふるまいとの関係

- 戦術設計の不変条件・方針は、今の版のコードのふるまい（コードを読んで洗い出した決まり。README と食い違うところはコードに合わせた）を残すことを基本にした。人の答え「今の機能をすべて残す」による。
- 今の版から変えたふるまいは無い。この作業の目的は、設計書を作ってコードと完全に一致させることで、機能の改善も仕様の変更もしない（人の答え。STORY-0001 の問い）。途中で AI が改善として入れた 6 つの変更（通信の版、発信側の版の確かめ、確認コードの 0000、一覧の表示、残った子のプロセスがあるときの終了コード、制御ソケットの置き場所の確かめ）は、すべて今の版のふるまいに戻した。
- コードを読んで気づいた、直したほうがよいかもしれないところ（この作業では直さない）：
  - 確認コードは、乱数が取れないとき 0000 になる（INV-0105）。
  - send か get だけを許しても一覧は見せるが、「相手にできること」の表示には ls が出ない（INV-0202・INV-0207）。
  - naisen run の出力をゆっくり読むと、成功したコマンドでも 255 になり、出力の終わりが欠けることがある。読まずに止めている間は、コマンドが終わっていても結果が返らない（INV-0305。枠を直接送って確かめた）。
  - 発信側か、--once の待ち受け側で打った naisen hangup は、電話が切れても終了コードが 1 になることがある（POL-0708。100 回中 21 回などの計測）。
  - naisen run … | head のように出力の読み手が先に閉じると、終了コードが 141 になる（POL-0302）。
  - index.html という名前のファイルは、gui のウィンドウの外へ受け取れない（POL-0403。実際に動かして確かめた）。
  - 項目がとても多いディレクトリ（2 万項目で確かめた）を一覧すると、通話ごと切れる（INV-0408・INV-0601）。
  - 裏で動くプロセスを残すコマンド（例：server & ）は、成功しても 3 秒後に 255 になる（INV-0305。同じ条件の小さなプログラムを動かして確かめた）。
  - 制御ソケットの置き場所が既にあるとき、所有者も権限も確かめない（POL-0703）。
  - --allow に空の値を渡すと、すべて許す（INV-0201）。

### 集約と状態

- 内線は、待ち受けの内線（Line）と発信の通話（OutgoingCall）に分けた。待ち受けは着信を待つ・呼び出す・通話する・また待つを繰り返すが、発信は 1 回の通話で終わるため、状態の移り変わりが違う。
- 実行・受け渡し・一覧・中継・流れ・更新は、1 回の依頼ごとの集約にした。受ける側で permission の判断が要る集約（Execution・Transfer・Relay）は、判断の前の状態（starting・requested・connecting）から断ったときの終わり（refused など）に進めるようにした。
- 相手にできることの限り（AccessPolicy）は状態を持たない。起動のときに決まり（declare）、通話の間は変わらない。
- 状態の移り変わりは、今の版のふるまい（listen.go・call.go・exec.go・selfupdate.go の流れ）に合わせた。

### 値の規約と、照合が未観測になる範囲

- 規約（convention）は文字として照合される。sdh が計算できるのは金額の端数処理だけなので、通しの流れの計算（FLOW-THROUGH）と経路の照合（ROUTE-CONSISTENT）は、端数の規約が無いため未観測のまま残る。
- 操作口（console）と、受け取って運ぶだけの内線（line の Grant）には、上流の値オブジェクトを書いていない。上流の型をそのまま使う（conformist・customer-supplier）ので、同じ名前の型を持たず、書くとコードとの名前の照合（MODEL-CODE-NAME）が成り立たないため。そのため次の照合が未観測になり、代わりに機能仕様の受入基準のテストで確かめる。
  - FLOW-0001（console の ExitStatus）：run の終了コードの受入基準（INV-0301・POL-0302・POL-0708）
  - FLOW-0002（line・console の Grant）：表示の文と判定の一致の受入基準（INV-0207・INV-0206・POL-0709）。画面の場所と限りの組み合わせごとに分ける
  - FLOW-0003（console の OutputText）：出力・標準入力の受入基準（INV-0302〜INV-0304）
  - FLOW-0004・TR-0001（console の Listing）：naisen ls の画面・--json・gui の一覧の受入基準（INV-0408）
  - FLOW-0005（console の CallInfo）：確認コードと発信の情報の表示の受入基準（INV-0105）

### 法則・北極星

- 案件の法則は 5 つ（ドメイン層はプロセス・ネットワーク・os に触れない、application 層はプロセスとネットワークに触れない）。業務の決まりを外の部品なしでテストでき、OS との境目を infrastructure 層の 1 か所にするため。target は名前の完全一致で当てる想定（os を禁じても path/filepath は使える）。
- 入口（cmd/naisen）は操作口の presentation で、各コンテキストの application・infrastructure を組み立てる。操作口はすべてのコンテキストの下流なので、組み込みの CONTEXT-BOUNDARY（下流から上流への依存だけを認める）に当たらない。LAYER-DIRECTION はドメイン層の依存だけを見るので、これにも当たらない。

### 環境変数の置き場所

- NAISEN_HOST・NAISEN_BIND・KOYA_PROFILE・container は line の infrastructure、NAISEN_SHELL は remote-exec の infrastructure、NAISEN_LINE・NAISEN_SOCK_DIR・XDG_RUNTIME_DIR は console の infrastructure、NAISEN_RELEASE_URL は self-update の infrastructure が読む。ドメイン層は環境変数を読まない（LAW-0004）。

### gui の置き場所

- gui.html は操作口の presentation（internal/console/ui）に置き、Go の embed で持つ。Web サーバー・合言葉・ブラウザーの起動は操作口の infrastructure。こちら側の一覧・ドロップしたファイルの受け取り・zip は file-transfer の application を呼ぶ（POL-0403）。

### 制御ソケットと番号

- 制御ソケットは操作口のもの（戦略設計）。番号の割り当て（INV-0102・INV-0113）は内線の決まりなので、line が番号の確保の口（NumberReservation）を決め、console の infrastructure が制御ソケットで中身を入れ、入口が組み合わせる（POL-0103）。line のコードは console を import しない。

### 時間の値

- 今の版の時間の値はすべて残す：最初の枠を待つ 10 秒、発信の接続 5 秒（TCP の keepalive は 15 秒）、応答を待つ 15 分 15 秒、着信の確かめ 15 分、話し中の断りを書く 5 秒、電話帳の TCP の接続 1 秒・つながってからのやり取り 2 秒、UDP の返事を待つ 800 ms、生きたソケットの確かめ 500 ms、制御ソケットへの接続 3 秒、転送の接続 10 秒、子のプロセスを待つ 3 秒、gui のヘッダー 10 秒・閉じた後 5 秒（2 秒ごとに確かめる）、self-update の 1 回の取得 10 分。

## 次の工程に回したこと

- 機能仕様で、各不変条件・方針を受入基準にする。特に、条件の組み合わせが多い FLOW-0002（どの画面に何を出すか）は、組み合わせごとに受入基準を分ける。
- リリースのビルドスクリプトと self-update の名前の約束（INV-0801）、self-update --check の終了コード（INV-0804）を受入基準にする。
- Claude Code のプラグイン（SKILL.md）と README のコマンドの一致は、実装と検証で確かめて記録する。

### 並べ替えで決めたこと（実装）

- 北極星（`polestars.yaml`）には登録しない。今回は、すでに動いているコードを区分に沿って並べ替えただけで、手本として選び比べた型ではないため。次に機能を足すときに、よい手本になったものを登録する。
- 通話の通信路の口（`Channel`）と、この電話につながる網の口（`Network`・`Door`・`Incoming`）は、line の application 層に置いた。実際の TCP・UDP は line の infrastructure 層、流れの多重化は transport の infrastructure 層が受け持ち、`cmd/naisen/phone.go` が組み合わせる。
- 最初の取り交わしの枠（`HandshakeFrame`）と通信路の枠（`Frame`）は別の型にし、バイト列の形（長さ 4 バイト 2 つと JSON）を読み書きする関数だけを共有した。版によらず変えないものと、版で変わるものを分けるため。
- 制御ソケットの `status`・`hangup` は通信路に流さず、console の infrastructure 層で答える。相手側に送る依頼ではないため。
- `naisen help` の文は、画面に出るふるまいなので、コードと食い違う箇所（ホストを探す順など）も変えていない。README とスキルの説明は、コードの動きに合わせて直した。
- 目視のやり直し：最初の目視は、`scripts/build-release.sh`（当時の区分は self-update）が `cmd/naisen/main.go` に依存すると書き、CONTEXT-BOUNDARY の誤りが出た。呼び出し元が「外のコマンドの実行は依存ではない」という基準を渡して書き直させ、誤りはいったん消えたが、検証の domain-reviewer が、この直しは妥当でないと判断した（スクリプトは `-X main.version` で `main.go` の変数を名指ししていて、依存は本当にある）。区分を console に移し、基準を渡さずに別の担当が目視し直した。
- 集約の状態のうち、Update・Transfer・OutgoingCall と Relay の一部は、手順の進みを記録するだけで、判断には使わない（手順の順番はコードの流れが決める）。Update の次の進み方は、版を比べた結果（Decision）が決める。StreamFlow の状態は、コードでは項目を持たず、流れの表にあるか無いかで表す。Line の呼び出し中は、着信を待っているときにしか始まらない。待ち受けの Ctrl-C での終わり（close_line）は、プロセスが終わるので、コードでは状態を変えない。
- 出来事（CallPlaced・GrantDeclared・CommandFinished など）は、設計書の上の言葉で、同じ名前の型はコードに無い。手順の中の呼び出しと結果で伝える。
- 値オブジェクトのうち RemotePath・TransferStats・OutputText・InputText は、コンテキストの境目では文字列・バイト列で受け渡し、型は上流の中だけで使う。Grant は、操作口と入口では判断の口（Judge）に包んで渡し、CallInfo は、操作口では内線の関数の戻り値として使うだけ。REL-0001 の Stream は、内線では自分の口（Channel）を通して使い、流れの型には触れない。gui のこちら側のパスも、解き方が同じなので RemotePath の手順で解く（INV-0401）。
- 転送の書き方（ポートと宛先）は port-forward の関数で読み、それぞれの誤りの文は操作口が出す。
- パーミッションの値（INV-0405・POL-0403）は、ファイルを作る infrastructure 層に置いた。OS のパーミッションの決まりと切り離せないため。電話帳の TCP の期限（1 秒・2 秒。POL-0104）も、接続を作る infrastructure 層に置いた（UDP の返事を待つ 800 ms は application 層）。
- 使わない項目の型が違う枠も、読めない枠として扱う（INV-0601。前の版のコードと同じ）。そのため、枠を読む所では、HandshakeFrame は通信路の項目の型も、通信路は hello の項目の型も確かめる。
- 同じ名前で意味の違うもの：permission の `Grant`（相手にできること）と、transport の流量の空きを増やす関数 `Grant`。`Phone`・`OnCall` は、line の application 層（電話そのもの）と console の infrastructure 層（制御ソケットの側から見た電話）にある。区分が違うので、名前は変えていない。
