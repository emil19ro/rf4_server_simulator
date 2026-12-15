# rf4_server_simulator

[中文](README.md) · [English](README.en.md) · [Русский](README.ru.md) · [Français](README.fr.md)

**OpenFisherCommunity が共同で維持している、オープンソースの釣りゲーム向けローカルサーバーシミュレーターです。**

自分のパソコンの上で、ロッドの準備、エサの選択、キャスト、ファイトから、成長、クラフト、クエスト、コレクションまで、釣りの暮らしを体験できます。本プロジェクトはローカルでのプレイ、学習と研究、コミュニティでの共同作業を目的としており、信頼できる LAN 内での導入にも対応します。

[正式版をダウンロード](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) · [プレビュー版を試す](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases) · [クイックスタート](#クイックスタート) · [コミュニティ](#コミュニティ) · [ドキュメントセンター](docs/README.md)

> **本プロジェクトは無料かつオープンソースで、現在も開発を続けています。** メンテナーは一切の料金を徴収しておらず、サーバー、まとめパック、インストール作業の販売も行いません。チャージ、寄付、スポンサーも受け付けません。プロジェクト名をかたる有料の行為にはご注意ください。
>
> これはサーバーシミュレーターであり、ゲーム本体は含まれません。現在の対応クライアントは **4.0.25034** です。

## 現在すぐに遊べる内容

以下は現在の `main` ブランチで実装済みの主な遊びと機能です。正式版・プレビュー版の具体的な対応範囲は、それぞれのリリースノートを参照してください。

| 方向性 | 実装済みの遊びと機能 |
| --- | --- |
| **釣りと探索** | 浮き釣り、底釣り、ルアー、海釣りに関する一連の流れ。マップ移動、ボートのレンタル、複数ロッドと多針仕掛け。キャスト、アタリ、合わせ、ファイト、生簀へのキープとリリース。 |
| **魚探しと誘魚** | エサの嗜好、天候と昼夜による食いの変化、水深（レイヤー）と着水点の環境、魚群の分布、マキエと PVA、大物狙い、海図のソナーによる魚群。一部のルールは管理画面で有効化または調整が必要です。 |
| **タックルとクラフト** | 仕掛けの組み立てと分解、ルアーのフック交換、自作リーダーとマキエ、レシピテンプレートの保存。装備の積載量、耐久とファイトによる摩耗、工房での診断と修理。 |
| **成長とチャレンジ** | レベルの経験値、スキルと装備のボーナス、レベルアップのギフト、実績、資格クエストと一部のイベントクエスト、ハッピーアワー。 |
| **図鑑とコレクション** | 釣果の記録、レア魚の図鑑、水域のトロフィー、魚種ごとのマイルストーン表彰。カードのドロップ、カードアルバムの収集、カードの売却とラミネート報酬。 |
| **日常と取引** | ショップでの購入と返品、魚市場での売却、カフェの注文、食べ物と飲み物による状態回復、焚き火、加工、メールの添付品、自宅の倉庫と戦利品ボックス。 |
| **ゲーム内アシスタント** | 「魚検索アシスタント」で魚種、エサ、エリアの提案を確認できます。「タックルアシスタント」では満タン赤でも切れない保護やスタミナの読み上げを選べます。 |
| **ローカル管理** | ランチャーでサービスをまとめて起動・停止し、ログを確認してゲームを起動できます。Web の管理画面ではキャラクター、バックパック、スキル、ショップ、魚の食い、エサのルール、メールを管理できます。 |

具体的な仕様、切り替え、適用範囲については、[釣りの仕様](docs/gameplay.md)、[管理コンソール](docs/admin-console.md)、[ドキュメントセンター](docs/README.md) を参照してください。

## クイックスタート

### Windows：ダウンロードしてすぐ遊べる

**Go をインストールする必要はなく、自分でビルドする必要もありません。**

完全版 ZIP には、対応チャネルの最新 OFCL ツール（`bin\launcher.exe`、`bin\RF4 开源版启动器.exe`、`bin\join-config-key.exe`）と、ローカルサーバーを信頼する `bin\join.json` が自動的に含まれます。別途クライアントをダウンロードしたり手動で結合したりする必要はありません。

1. [Releases](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) を開き、名前が `windows-amd64.zip` で終わる配布パッケージをダウンロードして、完全に展開します。`Source code` は選ばないでください。
2. **4.0.25034** のクライアントを用意します。展開後の `快速开始.txt` が、そのパッケージで最初に行う操作の唯一の手順です。この README は入口の選択だけを説明します。
3. `启动服务器.cmd`（`bin\launcher.exe` と同じ）をダブルクリックし、[ローカルコントロールセンター](http://127.0.0.1:9500/) が準備できるまで待ちます。この入口はサービスと管理画面だけを起動し、ゲームへのログインは行いません。
4. `加入服务器.cmd`（`bin\RF4 开源版启动器.exe` と同じ）をダブルクリックします。ローカルプレイでは `127.0.0.1:443` を使用します。管理画面「プレイヤーアカウント」で作成したアカウントを優先してください。アカウントが見つからない場合に限り、互換アカウント `gateway.login_account` / `login_password`（テンプレート既定 `player` / `player123`）が引き続き使えます。LAN に公開する前に必ず変更してください。LAN の場合はホストから案内されたアドレスを入力します。ログインツールが証明書、hosts、ゲームセッションを準備してクライアントを起動します。Windows の UAC が出たら許可し、クライアントが自動検出されない場合は `rf4_x64.exe` を選択してください。
5. キャラクターやゲーム設定を管理する場合は、コントロールセンターの `http://127.0.0.1:9500/admin/` を開きます。Windows 完全版の既定管理者は `admin` / `admin123` です。

最近マージされた機能を試したい場合は、[すべてのリリース](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases) で **Pre-release** と表示されたプレビューを選んでください。プレビュー版は更新が速い反面、十分な検証が済んでいない変更を含むことがあります。更新の前にセーブデータと設定をバックアップしてください。詳細は[データとバックアップ](docs/deploy.md#数据)を参照してください。

### Docker またはソースコード開発

リポジトリのルートで、Compose を使ってサーバーを起動します：

```sh
docker compose -f docker/compose.yaml up -d --build --wait
```

Docker モードの管理画面は `http://127.0.0.1:8080/` で、クライアントは別途設定して起動する必要があります。対応プラットフォーム、セーブデータ、接続手順は [Docker Compose ガイド](docker/README.md) を参照してください。ほかに [Docker 単一コンテナ構成](DOCKER.md) もあり、どちらかを選べます。

リポジトリ直下の `start-server.cmd` と `package-server.cmd` は開発者向けです。Go **1.27.3+** が必要で、OFCL launcher/join は含まれず、Release/Preview が生成する Windows 完全版の代わりにはなりません。自分でビルドし、設定して手動で起動する場合は、[デプロイガイド](docs/deploy.md) を参照してください。

旧 `一键启动服务端.cmd` と `一键打包服务端.cmd` は、それぞれ `start-server.cmd` と `package-server.cmd` に改名されました。

## 現在の進捗

- **一通りつながった部分**：ローカルログイン、マップとキャラクター、タックルの組み立て、釣りの精算、成長とコレクション、取引とクラフト、管理画面までがつながっており、実際のプレイを通じて細部を継続的に補完しています。
- **継続的に改善中**：釣り方や装備の組み合わせごとの手触り、数値、互換性、イベントなど非コアシステムの対応範囲、長時間プレイ時の安定性。
- **残る制約**：一部のルールはローカルシミュレーションであり、オリジナルの確率、生態、経済、すべてのイベントを完全には再現していません。プロトコルの応答があることは、対応する遊びが完全に実装済みであることを意味しません。他のクライアントバージョンは未検証です。

最新の変更は [リリースノート](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases) を、問題と議論は [Issues](https://github.com/OpenFisherCommunity/rf4_server_simulator/issues) を参照してください。実際に遊んだ感想のフィードバックや、仕様の確認、テストの追加へのご協力を歓迎します。

## コミュニティ

| チャンネル | 入口 |
| --- | --- |
| **Discord** | [OpenFisherCommunity に参加](https://discord.gg/qaEQEG3TS) |
| **QQ 交流グループ 4** | `1134665746` |
| **QQ 交流グループ 5** | `1135201674` |
| QQ 交流グループ 1 | `379233540`（リリースで満員と記載） |
| QQ 交流グループ 2 | `225460820`（リリースで満員と記載） |
| QQ 交流グループ 3 | `1128152596`（リリースで満員と記載） |
| 不具合と提案 | [GitHub Issues](https://github.com/OpenFisherCommunity/rf4_server_simulator/issues) |

QQ グループの情報は、プロジェクトのリリースで公表されている交流グループをそのまま使用しています。問題を報告する際は、リリースのバージョン、クライアントのバージョン、再現手順を書き、アカウント、トークン、個人のパスを削除したログやスクリーンショットを添えてください。

Pull Request による開発への参加、ドキュメントの改善、リグレッションテストの追加を歓迎します。送信の前に[コントリビューションガイド](CONTRIBUTING.md)をお読みください。開発の入口とリポジトリの取り決めは [CLAUDE.md](CLAUDE.md) を参照してください。コードを書き、テストに参加し、問題を報告し、修正の検証を手伝ってくださるすべての方に感謝します。

## ドキュメント案内

- **プレイ開始とデプロイ**：[デプロイガイド](docs/deploy.md) · [Docker Compose](docker/README.md) · [Docker 単一コンテナ](DOCKER.md)
- **遊びと管理**：[釣りの仕様](docs/gameplay.md) · [管理コンソール](docs/admin-console.md) · [カフェの注文](docs/cafe_orders.md)
- **開発と調査**：[アーキテクチャ概要](docs/architecture.md) · [仕様のコード索引](docs/mechanism-map.md) · [デバッグワークフロー](docs/debugging-workflow.md)
- **全目次**：[ドキュメントセンター](docs/README.md)

## Star History

本プロジェクトが役に立ったら、Star を付けていただくか、釣りとオープンソースが好きな方に共有していただけるとうれしいです。

<a href="https://www.star-history.com/#OpenFisherCommunity/rf4_server_simulator&amp;Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=light" />
    <img alt="rf4_server_simulator の Star 増加グラフ（手描きスタイル）" src="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=light" width="800" />
  </picture>
</a>

## ライセンスとプロジェクトの位置づけ

[MIT ライセンス](LICENSE) を採用しています。本プロジェクトはローカルでのプレイ、学習と研究、信頼できる LAN 内での交流を目的とし、私設サーバーの運営や商業サービスを目的としていません。ゲーム本体や無断のクライアント資産は提供しません。適用される法令、ゲームの利用規約、権利者の要請を守ってください。

## Mod マネージャー

現在、草稿段階の [Mod マネージャー](https://github.com/OpenFisherCommunity/OFCM) も進めています。継続的に改善中です。オープンソースのコントリビューターや Mod 作者の皆さんによる改善や、これを土台にした機能開発を歓迎します。
