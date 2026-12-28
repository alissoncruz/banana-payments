# banana-payments

Serviço de cobrança Pix da Lua Delivery. Cria o QR Code no Mercado Pago, confirma o pagamento e avisa o backend da loja.

## Rodar

```bash
cp .env.template .env
go test ./...
go run ./cmd/pix
```

O processo escuta `PORT` (padrão 8080). `GET /health` responde se o banco aceita conexão.

## Rotas

- `POST /internal/charges` cria a cobrança. Exige `Authorization: Bearer $PIX_INTERNAL_SECRET`.
- `GET /internal/charges/{id}` consulta a cobrança. Mesma autenticação.
- `POST /internal/charges/{id}/cancel` invalida uma cobrança pendente. Mesma autenticação.
- `POST /webhooks/mercadopago` recebe o aviso do Mercado Pago no endereço público.

As credenciais do Mercado Pago ficam só neste serviço.

## Banco

As cobranças ficam no schema `pix` do Neon da loja. O usuário de banco deve acessar só esse schema. O schema já existe; o serviço cria a tabela se ela ainda não estiver lá.
