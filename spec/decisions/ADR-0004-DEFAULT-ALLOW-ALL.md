---
format: sdh/decision@1
id: ADR-0004-DEFAULT-ALLOW-ALL
title: --allow を付けなければ、受けた相手にすべての依頼を許す
relates_to: [permission, FLOW-0002-GRANT]
rejected:
  - { option: 既定では何も許さず、許すことを --allow で書いたときだけ許す, reason: 人が「今どおりすべて許す」と答えた（STORY-0001 の問い）。今の使い方では毎回 --allow が要るようになる }
---
# ADR-0004-DEFAULT-ALLOW-ALL --allow を付けなければ、受けた相手にすべての依頼を許す

- 日付：2026-12-21

## 背景

ストーリーの「隔離を保ったまま」から見ると、既定で何も許さないほうが安全である。一方、今の naisen は既定ですべて許し、確認コードで確かめた相手を信用する使い方をしている。

## 選んだもの

今どおり、--allow・--allow-cmd を付けなければすべて許す。限りたいときだけ付ける。人から聞いた（STORY-0001、stage: strategy）。

## 選ばなかったもの

既定で何も許さない案。理由は先頭の rejected に書いた。

## 結果

お互いにできることは、着信の確かめ・通話の開始時・naisen status に出す（FLOW-0002-GRANT）。受ける側の利用者は受ける前に、受けると発信側が自分のマシンで何をできるかを、頼む側は断られる前に相手でできることを知る。画面の無い側（--auto で待つ側、端末なしで発信した側）は naisen status で見る。
