# Fix AWS Emulator errors from another container

A client in another container calls `https://aws:9297` and fails, but the same call works on
the host. The cause is the certificate: the emulator certificate names only `localhost`,
`127.0.0.1` and `::1` ([aws/aws-emulator#23](https://github.com/aws/aws-emulator/issues/23)).

**The short fix:** start this image with `EMULATOR_TLS_NAMES=aws`, where `aws` is the service
name. Then give the client the file `tls-ca.pem`. You do not turn off TLS verification.

## Find your error

| Error text | Client | Fix |
|---|---|---|
| `SSL validation failed for https://aws:9297/ hostname 'aws' doesn't match either of 'localhost', '127.0.0.1'` | AWS CLI | [Add the service name to the certificate](#add-the-service-name-to-the-certificate) |
| `ERR_TLS_CERT_ALTNAME_INVALID Hostname/IP does not match certificate's altnames: Host: aws. is not in the cert's altnames` | Node.js, AWS SDK for JavaScript v3 | [Add the service name to the certificate](#add-the-service-name-to-the-certificate) |
| `SSL: no alternative certificate subject name matches target hostname 'aws'` | curl | [Add the service name to the certificate](#add-the-service-name-to-the-certificate) |
| `Could not connect to the endpoint URL: "https://127.0.0.1:9297/"` | AWS CLI | [Do not use 127.0.0.1](#could-not-connect-to-127001) |
| `getaddrinfo ENOTFOUND sqs.us-east-1.localhost` for SQS calls only | AWS SDK for JavaScript v3 | [Set useQueueUrlAsEndpoint](#sqs-calls-fail-with-enotfound-or-econnrefused) |
| `connect ECONNREFUSED 127.0.0.1:9297` for SQS calls only | AWS SDK for JavaScript v3 | [Set useQueueUrlAsEndpoint](#sqs-calls-fail-with-enotfound-or-econnrefused) |

## Add the service name to the certificate

This Compose file is complete. Save it as `compose.yaml` and run
`docker compose run --rm tests`. The result is the account `000000000000`.

```yaml
services:
  aws:
    image: ghcr.io/xsavikx/aws-emulator:latest
    environment:
      EMULATOR_TLS_NAMES: aws
    volumes:
      - emulator:/home/emulator/.aws/emulator
  tests:
    image: public.ecr.aws/aws-cli/aws-cli:latest
    depends_on:
      aws: { condition: service_healthy }
    environment:
      AWS_ENDPOINT_URL: https://aws:9297
      AWS_CA_BUNDLE: /emulator/9297/tls-ca.pem
      AWS_SHARED_CREDENTIALS_FILE: /emulator/9297/emulator_credentials
      AWS_REGION: us-east-1
    volumes:
      - emulator:/emulator:ro
    command: ["sts", "get-caller-identity"]
volumes:
  emulator:
```

The image then starts a TLS front end. It serves a certificate that also has the name `aws`,
and it writes the CA to `tls-ca.pem`. For Node.js, set `NODE_EXTRA_CA_CERTS` to that file.

Use commas for more than one name, for example `EMULATOR_TLS_NAMES: "aws,aws.test"`.

## Use plain HTTP in a private network

Some clients cannot use a CA file. Set `EMULATOR_HTTP_PORT: "4566"` on the emulator and use
`AWS_ENDPOINT_URL: http://aws:4566` in the client. Do not publish this port on the host.

## Could not connect to 127.0.0.1

In a container, `127.0.0.1` is that container, not the host and not the emulator. Use the
service name, as in the Compose file above. As an alternative, share the network of the
emulator: set `network_mode: "service:aws"` on the client. Then `https://127.0.0.1:9297` and
`ca.pem` work without `EMULATOR_TLS_NAMES`.

## SQS calls fail with ENOTFOUND or ECONNREFUSED

The AWS SDK for JavaScript v3 sends SQS requests to the host in the queue URL. That host
depends on the emulator version, and it does not work in another container:

- Version 1.0.1534 returns `https://sqs.us-east-1.localhost:9297/000000000000/my-queue`. The
  request fails with `ENOTFOUND`. Where that name resolves, the request fails with
  `ERR_TLS_CERT_ALTNAME_INVALID`. This version has the same problem on the same host.
- Versions 1.0.1523 and 1.0.1538 return `https://127.0.0.1:9297/000000000000/my-queue`. The request fails
  with `ECONNREFUSED`.

Set this option. It works with all these versions:

```ts
const sqs = new SQSClient({ useQueueUrlAsEndpoint: false });
```

## More information

The errors and the fixes were tested on 2026-12-31 with emulator 1.0.1528. The SQS errors were
tested again on 2027-01-01 with emulator 1.0.1534 and 1.0.1538. The README has
all settings and limits of the front end:
[Call it from other containers](../README.md#call-it-from-other-containers).
