# step-ca-cloud-run

Smallstep `step-ca` を Google Cloud Run 上で動かし、クライアント証明書を発行する構成です。
Terraform が Artifact Registry、Secret Manager、Cloud Run に加えて、TiDB Cloud Serverless
または Google Cloud SQL for MySQL を作成します。`database_provider` Terraform 変数で
永続層を切り替えられます。

## 機能

- ACME の HTTP-01 / DNS-01
- cert-manager / `step-issuer` 用の JWK プロビジョナー
- 既存の X.509 クライアント証明書で認証する X5C プロビジョナー
- `certificate_dns_suffix` 配下だけを発行対象とするテンプレート制限
- X5C による `step ca renew`
- YubiKey 保持の Root CA 鍵による Intermediate CA の作成
- TiDB Cloud または Cloud SQL を step-ca の MySQL 永続層として利用
- Intermediate CA 鍵とパスワードを Secret Manager から Cloud Run へ投影

コンテナには Root / Intermediate / X5C trust root の公開証明書と JWK 公開鍵が含まれます。
Intermediate CA の秘密鍵はコンテナに含めず、Secret Manager の読み取り専用ボリュームから参照します。

Cloud Run の公開 HTTPS は Google が終端するため、コンテナ内の HTTP ゲートウェイが
loopback 上の step-ca HTTPS API へプロキシします。公開エンドポイント用の TLS 信頼と、
step-ca が発行する証明書の信頼は別です。

## 必要なもの

- Terraform 1.6 以降
- Go 1.23.7 以降
- `gcloud`, `openssl`, `jq`, `step` CLI
- Google Cloud の Artifact Registry、Cloud Build、Cloud Run、Secret Manager を作成する権限
- TiDB を使う場合: TiDB Cloud API キー
- Cloud SQL を使う場合: Cloud SQL を作成する権限と `roles/cloudsql.client` を付与する権限
- Root CA 作成用の Mac、Homebrew、OpenSSL 3、YubiKey PIV 対応デバイス

Dev Container / Codespaces では Go、Terraform、gcloud、`step` CLI が自動インストールされます。
Google Cloud には Application Default Credentials (ADC) を使用します。

## 1. Mac でリポジトリを取得する

YubiKey は MacBook に接続しているため、Root CA と Intermediate CA の作成は
**Codespaces ではなくローカル Mac のターミナルで実行します**。Codespaces の Linux VM は
MacBook の USB デバイスへ直接アクセスできません。

Mac にはこのリポジトリを別途 clone します。これにより、Codespaces と同じ
`pki/root-ca.cnf` と `pki/intermediate-ca.ext` を使用できます。

```sh
cd "$HOME"
git clone https://github.com/chip-in-v2/step-ca-cloud-run.git
cd step-ca-cloud-run
git pull --ff-only
ls -l pki/root-ca.cnf pki/intermediate-ca.ext
```

すでに clone 済みの場合は、次のように更新してから続行します。

```sh
cd "$HOME/step-ca-cloud-run"
git pull --ff-only
```

Git を使わず ZIP をダウンロードする場合は、Mac で次を実行します。

```sh
cd "$HOME"
curl -L \
  https://github.com/chip-in-v2/step-ca-cloud-run/archive/refs/heads/main.zip \
  -o step-ca-cloud-run.zip
unzip step-ca-cloud-run.zip
cd step-ca-cloud-run-main
ls -l pki/root-ca.cnf pki/intermediate-ca.ext
```

## 2. Mac で Root CA を作成する

YubiKey の PIV スロット 9c に Root CA 鍵を生成し、自己署名証明書を発行します。
Root CA の秘密鍵は YubiKey からエクスポートされません。

まず Homebrew で必要なコマンドをインストールし、macOS 標準の LibreSSL ではなく
Homebrew の OpenSSL 3 を使用します。

```sh
brew install openssl@3 libp11 yubico-piv-tool ykman opensc gh

export OPENSSL="$(brew --prefix openssl@3)/bin/openssl"
export OPENSSL_MODULES="$(brew --prefix libp11)/lib/ossl-modules"
export PKCS11_MODULE_PATH="$(brew --prefix yubico-piv-tool)/lib/libykcs11.dylib"

"$OPENSSL" version
"$OPENSSL" list -providers -provider pkcs11prov -provider default
```

初めて利用する YubiKey の場合は、PIN、PUK、management key を安全な値へ変更します。
初期値は PIN が `123456`、PUK が `12345678` です。management key は
`"$OPENSSL" rand -hex 24` で生成し、パスワードマネージャーへ保存してください。

```sh
ykman piv access change-pin
ykman piv access change-puk
ykman piv access change-management-key
```

スロット 9c に ECC P-384 鍵を生成します。次のコマンドは既存の鍵を置き換えるため、
再作成中以外は実行しないでください。

```sh
ykman piv keys generate 9c pki/root-ca-public.pem \
  --algorithm ECCP384 \
  --pin-policy ALWAYS \
  --touch-policy ALWAYS
```

実際の PKCS#11 トークン名とスロット 9c の object ID を調べます。

```sh
pkcs11-tool \
  --module "$PKCS11_MODULE_PATH" \
  --list-slots
```

出力の `token label` を次のコマンドへ指定します。例えば
`YubiKey PIV #19127012` の場合:

```sh
pkcs11-tool \
  --module "$PKCS11_MODULE_PATH" \
  --token-label 'YubiKey PIV #19127012' \
  --login \
  --type privkey \
  --list-objects
```

`Private key for Digital Signature` の `uri:` を `ROOT_KEY_URI` に設定します。
PIV スロット 9c は通常 PKCS#11 object ID `02` であり、`id=%9c` ではありません。
トークン名には実機のシリアル番号が含まれるため、次の例をそのまま使わず、
`pkcs11-tool` の出力値へ置き換えてください。

```sh
export ROOT_KEY_URI='pkcs11:token=YubiKey%20PIV%20%2319127012;id=%02;type=private'

"$OPENSSL" pkey \
  -provider pkcs11prov \
  -provider default \
  -in "$ROOT_KEY_URI" \
  -pubout
```

PIN の入力または YubiKey へのタッチ後に公開鍵が表示されれば、URI は正しいです。
CSR を作成して Root CA 証明書を自己署名し、証明書を YubiKey のスロット 9c に戻します。

```sh
yubico-piv-tool \
  -a verify-pin \
  -a request-certificate \
  -s 9c \
  -S "/CN=Chip-in Private Root CA/" \
  -i pki/root-ca-public.pem \
  -o pki/root-ca.csr

"$OPENSSL" x509 -req \
  -in pki/root-ca.csr \
  -signkey "$ROOT_KEY_URI" \
  -provider pkcs11prov -provider default \
  -set_serial 0x01 \
  -days 3650 \
  -sha384 \
  -extfile pki/root-ca.cnf \
  -extensions v3_root_ca \
  -out pki/root-ca.crt

ykman piv certificates import 9c pki/root-ca.crt
"$OPENSSL" verify -CAfile pki/root-ca.crt pki/root-ca.crt
```

## 3. Mac で Intermediate CA を作成する

同じ Mac のターミナルで Intermediate CA の鍵と証明書を作成します。
`ROOT_KEY_URI` は前の手順と同じターミナルで設定されたままにしてください。
別ターミナルを開いた場合は `ROOT_KEY_URI`、`OPENSSL`、`OPENSSL_MODULES`、
`PKCS11_MODULE_PATH` を再設定します。

```sh
export FQDN="ca.example.com"
umask 077

"$OPENSSL" rand -base64 32 > pki/intermediate-ca-password

"$OPENSSL" genpkey \
  -algorithm EC \
  -pkeyopt ec_paramgen_curve:prime256v1 \
  -aes-256-cbc \
  -pass file:pki/intermediate-ca-password \
  -out pki/intermediate-ca-key

"$OPENSSL" req -new \
  -key pki/intermediate-ca-key \
  -passin file:pki/intermediate-ca-password \
  -subj "/CN=${FQDN} Intermediate CA" \
  -out pki/intermediate-ca.csr

"$OPENSSL" x509 -req \
  -in pki/intermediate-ca.csr \
  -CA pki/root-ca.crt \
  -CAkey "$ROOT_KEY_URI" \
  -provider pkcs11prov -provider default \
  -CAcreateserial \
  -days 1825 \
  -sha384 \
  -extfile pki/intermediate-ca.ext \
  -extensions v3_intermediate_ca \
  -out pki/intermediate-ca.crt

"$OPENSSL" verify -CAfile pki/root-ca.crt pki/intermediate-ca.crt
```

## 4. Mac から Codespaces へ必要なファイルをコピーする

Mac で GitHub CLI にログインし、コピー先 Codespace の名前を確認します。

```sh
gh auth login
gh codespace list
export CODESPACE_NAME='your-codespace-name'
```

`gh codespace` コマンドが利用できない場合は、`gh auth refresh -h github.com -s codespace`
で必要な権限を追加してください。

次の4ファイルを Codespace のリポジトリへコピーします。

- `pki/root-ca.crt`
- `pki/intermediate-ca.crt`
- `pki/intermediate-ca-key`
- `pki/intermediate-ca-password`

```sh
gh codespace cp \
  -c "$CODESPACE_NAME" \
  -e \
  pki/root-ca.crt \
  pki/intermediate-ca.crt \
  pki/intermediate-ca-key \
  pki/intermediate-ca-password \
  'remote:/workspaces/$RepositoryName/pki/'
```

転送を確認するには、Codespaces のターミナルで次を実行します。

```sh
ls -l pki/root-ca.crt \
  pki/intermediate-ca.crt \
  pki/intermediate-ca-key \
  pki/intermediate-ca-password
```

GitHub CLI を使わない場合は、VS Code Explorer の `pki` フォルダーへ Mac から
4ファイルをドラッグ＆ドロップしても構いません。

`pki/intermediate-ca-key` と `pki/intermediate-ca-password` は秘密情報です。
Git へコミット・push せず、Codespaces 内でも `.gitignore` により除外されることを
`git status --ignored` で確認してください。Root CA 秘密鍵はYubiKey内にのみ保持され、
Codespaces へコピーしません。

## 5. Codespaces でプロビジョナー鍵と X5C trust root を作成する

cert-manager 用の JWK 鍵対を生成します。公開鍵とパスワード保護された秘密鍵 (JWE) は
イメージへ入ります。JWE の復号パスワードだけを Kubernetes の `step-issuer` 用 Secret
へ安全に転送します。

```sh
go run ./cmd/generate-jwk
```

生成されるファイル:

- `step-ca/config/jwk-provisioner-public.json`
- `step-ca/config/jwk-provisioner-encrypted-key.txt`
- `step-ca/config/jwk-provisioner-password.txt`

パスワードは Git や Secret Manager に平文で追加しないでください。暗号化 JWK は
CA の provisioner 一覧 API から配布されるため、step-issuer が取得・復号します。

X5C で認証に許可する既存 PKI の Root CA PEM を Codespaces の次へ配置します。
step-ca と同じ Root CA を指定すると、その PKI の全証明書へ発行権限を与えるため、
可能な限り用途を絞った別 CA を使用してください。

ファイルが Mac にある場合は、Mac で次を実行します。

```sh
gh codespace cp \
  -c "$CODESPACE_NAME" \
  -e \
  /path/to/existing-client-root-ca.crt \
  'remote:/workspaces/$RepositoryName/pki/x5c-root-ca.crt'
```

すでに Codespaces 内へ転送済みなら、Codespaces で次を実行します。

```sh
cp /path/to/existing-client-root-ca.crt pki/x5c-root-ca.crt
```

必要ファイルを検証します。

```sh
./scripts/validate-pki.sh
```

## 6. ADC とデータベース認証情報

Google Cloud ADC を設定します。

```sh
gcloud auth application-default login
gcloud config set project YOUR_GCP_PROJECT_ID
```

ヘッドレス環境では、権限を最小化したサービスアカウントの Workload Identity /
OIDC federation を使用してください。サービスアカウント鍵 JSON のコミットは避けます。

`database_provider = "tidb"` の場合は、TiDB Cloud の API キーを環境変数へ設定します。

```sh
export TIDBCLOUD_PUBLIC_KEY='...'
export TIDBCLOUD_PRIVATE_KEY='...'
```

Cloud SQL を使う場合は TiDB Cloud API キーは不要です。

## 7. Terraform の設定

サンプルをコピーして値を設定します。

```sh
cd terraform
cp terraform.tfvars.example terraform.tfvars
```

最低限、次の値を変更します。

```hcl
google_project_id     = "your-gcp-project-id"
certificate_dns_suffix = "clients.example.com"
database_provider      = "tidb" # "tidb" または "cloudsql"
```

TiDB Cloud を使う場合は `tidb_project_id` も設定します。

```hcl
tidb_project_id = "your-tidb-cloud-project-id"
```

Cloud SQL を使う場合は TiDB の設定は不要です。必要に応じてインスタンス名、マシンタイプ、
可用性を指定できます。

```hcl
database_provider           = "cloudsql"
cloudsql_instance_name      = "step-ca-mysql"
cloudsql_tier               = "db-f1-micro"
cloudsql_availability_type  = "ZONAL"
cloudsql_deletion_protection = false
```

Cloud SQL は MySQL 8.0 として作成され、Cloud Run の Cloud SQL volume から提供される
Unix ソケット `/cloudsql/<connection-name>` に接続します。Cloud Run 実行サービスアカウントには
`roles/cloudsql.client` を付与します。Cloud SQL の Public IP は有効ですが、Terraform は
authorized network を追加しません。

`certificate_dns_suffix` は CA の FQDN ではなく、発行を許可する証明書名です。
値は正規化され、該当ドメインと任意深度の子ドメインだけが JWK / ACME / X5C の
各プロビジョナーで許可されます。IP、URI、メールアドレス SAN は拒否されます。

Terraform state には Intermediate CA 鍵、パスワード、選択したデータベースの DSN と
SQL ユーザーパスワードが保存されます。
本番運用では暗号化されたリモート backend と厳格な state アクセス制御を使用してください。

`database_provider` の切り替えは既存データベースを自動移行しません。切り替えを適用すると、
旧プロバイダーのリソースが削除され、新しい空のデータベースが作成されます。既存の
SQL state と ACME アカウントが必要な場合は、`terraform apply` の前に MySQL データを
バックアップし、新しいデータベースへ移行してください。

## 8. デプロイ

初回デプロイ:

```sh
terraform init
terraform plan
terraform apply
```

Terraform の `local-exec` が `gcloud builds submit` を実行し、イメージを Artifact Registry
へ登録して Cloud Run へデプロイします。CA 証明書、JWK 公開鍵、Go ソースの変更に応じて
内容由来のイメージタグが変わり、Cloud Run の新しい revision が作成されます。
ソースやイメージ名の変更時はイメージを再ビルドしてから Cloud Run を更新します。
ビルド用リソースの ID を revision の annotation に含めるため、同じイメージ名で
再ビルドした場合も新しい revision への更新が行われます。
`Image ... not found` で apply が失敗した場合は、この修正を反映した後、
`terraform plan` で `terraform_data.container_image` の置き換えを確認し、
`terraform apply` を再実行してください。

デプロイ後の公開 URL は出力されます。

```sh
terraform output -raw cloud_run_url
terraform output -raw acme_directory_url
```

ACME directory はデフォルトで:

```text
https://<cloud-run-url>/acme/acme/directory
```

です。

## 9. cert-manager / step-issuer

StepIssuer の `url` には `terraform output -raw cloud_run_url` の値を設定します。
provisioner 名は `cert-manager`、`kid` は JWK 公開鍵の `kid` です。password Secret は
次のように作成します。

```sh
kubectl create secret generic step-issuer-provisioner-password \
  --from-file=password=step-ca/config/jwk-provisioner-password.txt
```

Cloud Run の公開通信を検証する TLS root は、Private PKI の Root CA ではなく公開
Web PKI です。`step-issuer` の `caBundle` は必須なので、OS の公開 CA bundle など、
`cloud_run_url` のサーバ証明書を検証できる PEM 群を Base64 エンコードして設定します。
発行されたクライアント証明書の検証には `pki/root-ca.crt` を使用します。

## 9.1 Codespaces から JWK でクライアント証明書を発行する

この手順はリポジトリのルートから実行します。`step` CLI は Dev Container / Codespaces の
作成時にインストールされます。作成済みの環境では、次のコマンドで追加できます。
`step-ca` のインストールは不要です。

```sh
go install github.com/smallstep/cli/cmd/step@v0.28.4
```

証明書テンプレートの修正前にデプロイした場合は、手順 8 の `terraform apply` で
修正版を再デプロイしてから発行を試してください。`image_tag` を固定している場合は、
Cloud Run が新しいイメージを使用できるようタグを変更してください。

デプロイ時に使用した JWK の暗号化秘密鍵とパスワード、および CA 証明書が Codespaces に
存在することを確認します。`CLIENT_NAME` は Terraform の `certificate_dns_suffix`
と同じ DNS 名、またはその子ドメインに変更してください。

```sh
step version
test -r step-ca/config/jwk-provisioner-encrypted-key.txt
test -r step-ca/config/jwk-provisioner-password.txt
test -r pki/root-ca.crt
test -r pki/intermediate-ca.crt

CA_URL="$(terraform -chdir=terraform output -raw cloud_run_url)"
CLIENT_NAME="test.clients.example.com"
umask 077
CLIENT_DIR="$(mktemp -d "${TMPDIR:-/tmp}/step-client.XXXXXXXX")"
```

各コマンドが成功したことを確認してから続けます。JWK の鍵とパスワードがデプロイ済みの
ものと異なる場合は発行できません。鍵を再生成せず、デプロイ時のファイルを使用します。

現在の CA 設定はトークンの audience として内部名 `localhost` を使用します。
そのため、公開 URL を audience とする通常の自動トークン生成ではなく、次のように
JWK で短命のワンタイムトークンを作成します。公開 URL への TLS 通信は OS の公開 CA
bundle で検証します。

```sh
TOKEN="$(
  jq -n --arg name "$CLIENT_NAME" '{sans: [$name]}' |
    step crypto jwt sign \
      --key step-ca/config/jwk-provisioner-encrypted-key.txt \
      --password-file step-ca/config/jwk-provisioner-password.txt \
      --iss cert-manager \
      --sub "$CLIENT_NAME" \
      --aud https://localhost/1.0/sign \
      --exp "$(($(date +%s) + 300))"
)"

step ca certificate "$CLIENT_NAME" "$CLIENT_DIR/client.crt" "$CLIENT_DIR/client.key" \
  --token "$TOKEN" \
  --ca-url "$CA_URL" \
  --root /etc/ssl/certs/ca-certificates.crt
unset TOKEN
```

トークンには発行権限があるため共有せず、コマンド実行中は同じ環境のプロセス一覧から
見える可能性にも注意してください。期限切れや使用済みの場合は新しいトークンを作成します。
秘密鍵は `CLIENT_DIR` の外にコピーせず、Git にコミットしないでください。

発行できたら DNS SAN、クライアント認証用途、証明書チェーンを確認します。
デフォルトの有効期間は 24 時間です。証明書にはサーバー認証用途も含まれます。

```sh
openssl x509 -in "$CLIENT_DIR/client.crt" -noout -subject -issuer -dates
openssl x509 -in "$CLIENT_DIR/client.crt" -noout -ext subjectAltName
openssl x509 -in "$CLIENT_DIR/client.crt" -noout -ext extendedKeyUsage
openssl verify -purpose sslclient -verify_hostname "$CLIENT_NAME" \
  -CAfile pki/root-ca.crt -untrusted pki/intermediate-ca.crt "$CLIENT_DIR/client.crt"
```

`client.crt: OK` と表示されれば、Private Root CA までのチェーンとクライアント認証用途を
検証できています。テスト後は `$CLIENT_DIR/client.key` を含む出力を安全に削除してください。

## 10. X5C による更新

X5C provisioner 名は `x5c` です。更新対象証明書を持つクライアントは
`step ca renew` で更新できます。X5C の有効期間制限により、発行証明書は認証に使った
証明書の期限を超えません。

```sh
step ca renew \
  --ca-url "https://<cloud-run-url>" \
  client.crt \
  client.key
```

既に step context に保存されている設定と公開 CA のシステム trust store が使われます。
Cloud Run のエンドポイントへ Private Root CA を通信 trust root として指定しないでください。

## Cloud Run / データベースの注意

- Cloud Run service account には Secret Manager の各 secret への accessor と Artifact
  Registry repository への reader を付与します。
- Cloud SQL 選択時は、同じ service account に `roles/cloudsql.client` も付与します。
- TiDB SQL user は `role_admin` です。Cloud SQL では database を Terraform が作成します。
- SQL ユーザーのパスワードは Terraform の `random_password` で生成し、DSN は
  Secret Manager にのみ転送されます。
- SQL state と ACME アカウントは選択した MySQL に保存されるため、Cloud Run の scale-to-zero や
  revision 再作成で失われません。
- Cloud Run の公開アクセスは `roles/run.invoker` の `allUsers` で許可しています。
  制限が必要な場合は前段の API Gateway / Load Balancer 認証を設計してください。

## 削除

```sh
cd terraform
terraform destroy
```

`terraform destroy` は Cloud Run、Artifact Registry repository、Secret Manager secret、
選択したデータベースプロバイダーのリソースを削除します。`cloudsql_deletion_protection = true`
の場合は、削除前に false へ変更して `terraform apply` してください。必要な CA 証明書・
秘密鍵・state・データベースを事前に安全な場所へバックアップしてください。

## Secret と Git

`.gitignore`、`.dockerignore`、`.gcloudignore` は Terraform state、Intermediate CA 鍵と
パスワード、JWK 復号パスワードを除外します。ignore 済みであることだけで安全とは限りません。
コミット前に `git status` と build context を必ず確認してください。

## License

This project is licensed under the [MIT License](./LICENSE).
