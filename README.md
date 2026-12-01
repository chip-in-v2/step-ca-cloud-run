# step-ca-cloud-run
クライアント証明書を発行するCA局を Google Cloud Run 上に構築する。
Smallstep `step-ca` のコンテナのイメージ作成し、それををCloud　Run にデプロイする IaC コードです。

## CA の機能

- ACME の HTTP-01 / DNS-01 に対応
- クライアントとなる k8s 上のシステムの cert-manager 連携には `step-issuer` を使用し、JWK プロビジョナーで証明書を発行
- X.509 (X5C) プロビジョナーで既存の証明書を使った認証・発行に対応。発行範囲は指定した DNS suffix に制限
- `step ca renew` による X.509 証明書の更新
- Cloud Run 上の CA は Intermediate CA でその証明書、Root CA の証明書などのデータはコンテナイメージ内に埋め込まれる
- Root CA の自己証明書、Intermediate CA でその証明書はローカルの MacOS で作成する
- Root CA のの秘密鍵は YubiKey に保持し、秘密鍵を取り出さずに署名できるようにする
- クライアント証明書の更新は X.509 (X5C) プロビジョナーと `step ca renew` を使用

## 必要なもの

- Google Cloud にサービスアカウントを作成できる権限
- 前項アカウントのトークンを作成できるユーザアカウント
- Mac の Homebrew、OpenSSL 3、YubiKey PIV 対応デバイス
- Terraform 1.6 以降
- TiDB Serverless にデータベースを作成できる APIキー

## Root CA の作成

YubiKey の PIV スロット 9c に鍵を生成し、OpenSSL の PKCS#11 provider 経由で自己署名 Root CA 証明書を発行します。Root CA の秘密鍵は YubiKey からエクスポートされません。Homebrew の各パッケージ構成によって provider / PKCS#11 module の場所が異なる場合は環境変数を調整してください。

```sh
brew install openssl@3 libp11 yubico-piv-tool ykman
export OPENSSL_MODULES="$(brew --prefix libp11)/lib/ossl-modules"
export PKCS11_MODULE_PATH="$(brew --prefix yubico-piv-tool)/lib/libykcs11.dylib"
export ROOT_KEY_URI='pkcs11:token=YubiKey%20PIV;id=%9c;type=private'

# PIV PIN / PUK / management key を安全な値に変更してから鍵を生成します。
ykman piv access change-pin
ykman piv access change-puk
ykman piv access change-management-key
ykman piv keys generate 9c root-public.pem \
  --algorithm ECCP384 --pin-policy ALWAYS --touch-policy ALWAYS
openssl list -providers -provider pkcs11prov -provider default

yubico-piv-tool -a verify-pin -a request-certificate \
  -s 9c -S "/CN=Private Root CA/" \
  -i root-public.pem -o root_ca.csr

openssl x509 -req \
  -in root_ca.csr \
  -signkey "$ROOT_KEY_URI" \
  -provider pkcs11prov -provider default \
  -set_serial 0x01 -days 3650 -sha384 \
  -extfile pki/root-ca.cnf -extensions v3_root_ca \
  -out root_ca.crt

ykman piv certificates import 9c root_ca.crt
openssl verify -CAfile root_ca.crt root_ca.crt
```

OpenSSL が `pkcs11prov` provider を見つけられない場合は `OPENSSL_MODULES` を provider の配置先に合わせてください。PKCS#11 の token 名や slot ID は `ykman piv info` と PKCS#11 module の情報に合わせて URI を調整します。`pki/root-ca.cnf` の CA 名も必要に応じて変更してください。

Root CA 証明書 `root_ca.crt` はクライアント端末の信頼ストアへ配布・登録します。Root CA の秘密鍵や中間 CA の秘密鍵は配布しないでください。

## Intermediate CA の作成

以下は作業用 Mac で鍵と CSR を作成し、YubiKey 上の Root CA で署名する例です。中間秘密鍵とパスワードはサーバーに安全に転送し、転送確認後に作業用コピーを安全に削除してください。

```sh
export FQDN="ca.example.com"
umask 077
openssl rand -base64 32 > intermediate_ca_password

openssl genpkey -algorithm EC \
  -pkeyopt ec_paramgen_curve:prime256v1 \
  -aes-256-cbc -pass file:./intermediate_ca_password \
  -out intermediate_ca_key

openssl req -new \
  -key intermediate_ca_key \
  -passin file:./intermediate_ca_password \
  -subj "/CN=${FQDN} Intermediate CA" \
  -out intermediate_ca.csr

openssl x509 -req \
  -in intermediate_ca.csr \
  -CA root_ca.crt -CAkey "$ROOT_KEY_URI" \
  -provider pkcs11prov -provider default \
  -CAcreateserial -days 1825 -sha384 \
  -extfile pki/intermediate-ca.ext -extensions v3_intermediate_ca \
  -out intermediate_ca.crt

openssl verify -CAfile root_ca.crt intermediate_ca.crt
```

X5C プロビジョナーは `--dns-suffix` で指定した DNS 名だけを許可するよう設定します。CA の FQDN ではなく、発行したい証明書の DNS suffix を指定してください。


## IaC

### Google Cloud

Google Cloud に対しては ADC ログイン（ヘッドレス認証）を使用します。適切な権限が付与されたサービスアカウントとそのトークンをが必要です。
（詳細手順未執筆）

### TiDB Serverless 

step-ca が使用する MySQL のデータベースを TiDB Serverless 上に構築します。
TiDB Serverless の API キーを Codespaces の環境変数 TIDBCLOUD_PUBLIC_KEY と TIDBCLOUD_PRIVATE_KEY に設定します。
（詳細手順未執筆）

### コンテナイメージのビルド

smallstep/step-ca をベースとして、前述の Root CA, Intermeidate CA の証明書や設定ファイルを含んだ形のコンテナイメージをビルドします。ただし、Intermeidate CA の秘密鍵は実行時に Secret Manager をマウントしたものを参照するように設定します。
（詳細手順未執筆）

### デプロイ

Terraform を使用して、以下のリソースをデプロイします。
- TiDB Serverless に MySQL のデータベースを作成
- Google Cloud の Artifact Registry にコンテナイメージを登録
- Intermeidate CA の秘密鍵を Secret Manager に登録
- Cloud Run でインターネットからアクセス可能な step-ca をデプロイ（公開URL、サーバ証明書は Cloud Run のデフォルトのものを使用）

（詳細手順未執筆）

## 削除

```sh
cd terraform
terraform destroy
cd ..
```

`terraform destroy` は Vultr インスタンスとそのローカルデータを削除します。必要な CA データを事前に別の安全な場所へバックアップしてください。DNS レコードは別途削除します。

## devcontainer / gitignore

`.devcontainer/devcontainer.json` は Codespaces / VS Code Dev Containers 用です。terraform と gcloud CLI が自動インストールされます。`.gitignore` は Terraform state、秘密鍵、生成済み CA 設定などを除外します。秘密情報が ignore されているだけで Git へ追加してよいわけではありません。

## License

This project is licensed under the [MIT License](./LICENSE).
