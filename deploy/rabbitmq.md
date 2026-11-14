# Local RabbitMQ

The API's Outbox worker uses RabbitMQ for durable confirmed publication and explicit-ACK consumption. The broker does not own registration facts; MySQL transactions own those facts and their Outbox rows. Duplicate deliveries are reduced to one effective notification by the transactional Inbox key. Retry budgets are finite and failed envelopes remain inspectable.

Windows portable setup uses the official compatible Erlang/OTP 27.3.4.6 and RabbitMQ 4.2.2 ZIP distributions. The setup script downloads fixed official GitHub release assets, verifies their SHA-256 digests, and runs the relocatable Erlang executable directly. It does not install a Windows service, invoke a system installer, or request elevation.

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\setup-portable-rabbitmq.ps1
```

The ZIP downloads can be resumed by rerunning the setup script. `-ToolRoot` and `-DownloadRoot` may override the local tool/cache directories. The script retains existing keys in the private `.data/setup/credentials.json`, generates independent random broker and node-cookie secrets, writes `.data/rabbitmq/rabbitmq.conf`, and updates the ignored `.env` with the actual broker URL/runtime paths. Neither secret belongs in version control or command output. Application startup runs `scripts/start-rabbitmq.ps1` when `START_LOCAL_RABBITMQ=true`.

AMQP binds to `127.0.0.1:5672`; Erlang distribution and epmd also bind to loopback. The development virtual host and user are both `careerlab`. The guest account is not used. The management web plugin is not enabled. Data and logs remain under the project `.data/rabbitmq`; stopping the application does not remove the broker's persisted data.

For an environment that already has Docker, the alternate deployment is:

```powershell
docker compose --env-file .env.rabbitmq -f deploy/compose.rabbitmq.yml up -d
```

Create an ignored local `.env.rabbitmq` with a generated `RABBITMQ_PASSWORD`, then set the application `RABBITMQ_URL` to the corresponding `amqp://careerlab:<password>@127.0.0.1:5672/careerlab`. The Compose file exposes only the local AMQP port and keeps broker data in a named volume. Docker is an alternative; it is not installed by this project.

The transport integration test requires both `MYSQL_TEST_DSN` and `RABBITMQ_TEST_URL`. It must use a disposable test schema and the configured development broker. Unit protocol doubles and direct `Deliver` calls alone are insufficient evidence of a real RabbitMQ publish/consume path. See the final validation record for the commands actually run in this session.
