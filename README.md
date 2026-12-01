# step-ca-cloud-run

Smallstep `step-ca` を Google Cloud Run 上で動かし、クライアント証明書を発行する構成です。
Terraform が TiDB Cloud Serverless、Artifact Registry、Secret Manager、Cloud Run を作成します。

## 機能

- ACME の HTTP-01 / DNS-01
- cert-manager / `step-issuer` 用の JWK プロビジョナー
- 既存の X.509 クライアント証明書で認証する X5C プロビジョナー
- `certificate_dns_suffix` 配下だけを発行対象とするテンプレート制限
- X5C による `step ca renew`
- YubiKey 保持の Root CA 鍵による Intermediate CA の作成
- TiDB Cloud を step-ca の MySQL 永続層として利用
- Intermediate CA 鍵とパスワードを Secret Manager から Cloud Run へ投影

コンテナには Root / Intermediate / X5C trust root の公開証明書と JWK 公開鍵が含まれます。
Intermediate CA の秘密鍵はコンテナに含めず、Secret Manager の読み取り専用ボリュームから参照します。

Cloud Run の公開 HTTPS は Google が終端するため、コンテナ内の HTTP ゲートウェイが
loopback 上の step-ca HTTPS API へプロキシします。公開エンドポイント用の TLS 信頼と、
step-ca が発行する証明書の信頼は別です。

## 必要なもの

- Terraform 1.6 以降
- Go 1.23.7 以降
- `gcloud`, `openssl`, `jq`
- Google Cloud の Artifact Registry、Cloud Build、Cloud Run、Secret Manager を作成する権限
- TiDB Cloud API キー
- Root CA 作成用の Mac、Homebrew、OpenSSL 3、YubiKey PIV 対応デバイス

Dev Container / Codespaces では Go、Terraform、gcloud が自動インストールされます。
Google Cloud には Application Default Credentials (ADC) を使用します。

## 1. Root CA の作成

YubiKey の PIV スロット 9c に鍵を生成し、OpenSSL の PKCS#11 provider で自己署名
Root CA 証明書を発行します。Root CA の秘密鍵は YubiKey からエクスポートされません。

```sh
brew install openssl@3 libp11 yubico-piv-tool ykman
export OPENSSL_MODULES="$(brew --prefix libp11)/lib/ossl-modules"
export PKCS11_MODULE_PATH="$(brew --prefix yubico-piv-tool)/lib/libykcs11.dylib"
export ROOT_KEY_URI='pkcs11:token=YubiKey%20PIV;id=%9c;type=private'

# 初回利用時は PIN / PUK / management key を安全な値へ変更します。
ykman piv access change-pin
ykman piv access change-puk
ykman piv access change-management-key

ykman piv keys generate 9c root-public.pem \
  --algorithm ECCP384 \
  --pin-policy ALWAYS \
  --touch-policy ALWAYS
openssl list -providers -provider pkcs11prov -provider default

yubico-piv-tool \
  -a verify-pin \
  -a request-certificate \
  -s 9c \
  -S "/CN=Private Root CA/" \
  -i root-public.pem \
  -o pki/root_ca.csr

openssl x509 -req \
  -in pki/root_ca.csr \
  -signkey "$ROOT_KEY_URI" \
  -provider pkcs11prov -provider default \
  -set_serial 0x01 \
  -days 3650 \
  -sha384 \
  -extfile pki/root-ca.cnf \
  -extensions v3_root_ca \
  -out pki/root_ca.crt

ykman piv certificates import 9c pki/root_ca.crt
openssl verify -CAfile pki/root_ca.crt pki/root_ca.crt
```

OpenSSL が `pkcs11prov` を見つけない場合は `OPENSSL_MODULES` を調整します。
token 名や slot ID は `ykman piv info` と実際の PKCS#11 module に合わせてください。

`pki/root_ca.crt` はクライアントの証明書信頼ストアへ配布します。Root CA の秘密鍵は
YubiKey 内にのみ保持してください。

## 2. Intermediate CA の作成

作業用 Mac で Intermediate CA 鍵を作成し、YubiKey 上の Root CA で署名します。

```sh
export FQDN="ca.example.com"
umask 077
openssl rand -base64 32 > pki/intermediate_ca_password

openssl genpkey \
  -algorithm EC \
  -pkeyopt ec_paramgen_curve:prime256v1 \
  -aes-256-cbc \
  -pass file:pki/intermediate_ca_password \
  -out pki/intermediate_ca_key

openssl req -new \
  -key pki/intermediate_ca_key \
  -passin file:pki/intermediate_ca_password \
  -subj "/CN=${FQDN} Intermediate CA" \
  -out pki/intermediate_ca.csr

openssl x509 -req \
  -in pki/intermediate_ca.csr \
  -CA pki/root_ca.crt \
  -CAkey "$ROOT_KEY_URI" \
  -provider pkcs11prov -provider default \
  -CAcreateserial \
  -days 1825 \
  -sha384 \
  -extfile pki/intermediate-ca.ext \
  -extensions v3_intermediate_ca \
  -out pki/intermediate_ca.crt

openssl verify -CAfile pki/root_ca.crt pki/intermediate_ca.crt
```

## 3. プロビジョナー鍵と X5C trust root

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

X5C で認証に許可する既存 PKI の Root CA PEM を次へ配置します。
step-ca と同じ Root CA を指定すると、その PKI の全証明書へ発行権限を与えるため、
可能な限り用途を絞った別 CA を使用してください。

```sh
cp /path/to/existing-client-root-ca.crt pki/x5c_root_ca.crt
```

必要ファイルを検証します。

```sh
./scripts/validate-pki.sh
```

## 4. ADC と TiDB Cloud API キー

Google Cloud ADC を設定します。

```sh
gcloud auth application-default login
gcloud config set project YOUR_GCP_PROJECT_ID
```

ヘッドレス環境では、権限を最小化したサービスアカウントの Workload Identity /
OIDC federation を使用してください。サービスアカウント鍵 JSON のコミットは避けます。

TiDB Cloud の API キーを環境変数へ設定します。

```sh
export TIDBCLOUD_PUBLIC_KEY='...'
export TIDBCLOUD_PRIVATE_KEY='...'
```

## 5. Terraform の設定

サンプルをコピーして値を設定します。

```sh
cd terraform
cp terraform.tfvars.example terraform.tfvars
```

最低限、次の値を変更します。

```hcl
google_project_id     = "your-gcp-project-id"
certificate_dns_suffix = "clients.example.com"
tidb_project_id        = "your-tidb-cloud-project-id"
```

`certificate_dns_suffix` は CA の FQDN ではなく、発行を許可する証明書名です。
値は正規化され、該当ドメインと任意深度の子ドメインだけが JWK / ACME / X5C の
各プロビジョナーで許可されます。IP、URI、メールアドレス SAN は拒否されます。

Terraform state には Intermediate CA 鍵、パスワード、TiDB DSN が保存されます。
本番運用では暗号化されたリモート backend と厳格な state アクセス制御を使用してください。

## 6. デプロイ

初回デプロイ:

```sh
terraform init
terraform plan
terraform apply
```

Terraform の `local-exec` が `gcloud builds submit` を実行し、イメージを Artifact Registry
へ登録して Cloud Run へデプロイします。CA 証明書、JWK 公開鍵、Go ソースの変更に応じて
内容由来のイメージタグが変わり、Cloud Run の新しい revision が作成されます。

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

## 7. cert-manager / step-issuer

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
発行されたクライアント証明書の検証には `pki/root_ca.crt` を使用します。

## 8. X5C による更新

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

## Cloud Run / TiDB の注意

- Cloud Run service account には Secret Manager の各 secret への accessor と Artifact
  Registry repository への reader だけを付与します。
- TiDB SQL user は `role_admin` で、step-ca が database と必要な table を作成します。
- TiDB のパスワードは Terraform の `random_password` で生成し、DSN は
  Secret Manager にのみ転送されます。
- SQL state と ACME アカウントは TiDB に保存されるため、Cloud Run の scale-to-zero や
  revision 再作成で失われません。
- Cloud Run の公開アクセスは `roles/run.invoker` の `allUsers` で許可しています。
  制限が必要な場合は前段の API Gateway / Load Balancer 認証を設計してください。

## 削除

```sh
cd terraform
terraform destroy
```

`terraform destroy` は Cloud Run、Artifact Registry repository、Secret Manager secret、
TiDB Cloud cluster と SQL user を削除します。必要な CA 証明書・秘密鍵・state を
事前に安全な場所へバックアップしてください。

## Secret と Git

`.gitignore`、`.dockerignore`、`.gcloudignore` は Terraform state、Intermediate CA 鍵と
パスワード、JWK 復号パスワードを除外します。ignore 済みであることだけで安全とは限りません。
コミット前に `git status` と build context を必ず確認してください。

## License

This project is licensed under the [MIT License](./LICENSE).
