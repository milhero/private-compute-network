# Security

## Reporting a problem

Please report it in private: on GitHub under *Security*, *Report a vulnerability*. An issue would tell
everybody before there is a fix. Say which version you run (`pcn --version`), on which systems, and how to
see the problem.

Fixes go into the newest release only.

## What pcn protects

- The hub answers only to devices with a certificate of its own authority. A device gets one with a code
  that works once, and only after a person has let it in.
- A certificate names what its owner may do. A device that only runs jobs cannot send any, and one that
  sends jobs for some projects cannot see the others.
- A job runs in a container of its own that is deleted afterwards. It reaches the internet unless it says
  `network: none`, but neither the home network nor the device it runs on.
- Secrets are encrypted on the hub, go to the jobs that name them and are cut out of the logs.
- The hub signs every result, and `pcn` writes nothing into a project that does not match.
- `pcn ui` answers only the user who started it.

A way around one of these is a security problem, also when it takes a device that is already in the
network.

## What it does not protect

- Whoever may send jobs to a device can use its processor and memory within its limits, for anything.
- Whoever controls the hub controls the network: it issues the certificates and keeps the secrets.
- Containers share the kernel of the device on Linux and in WSL. Do not send jobs you do not trust.
- A job can write a secret it was given into its results or its cache. Only the log is cleaned.
- On Linux and in WSL the account of the agent, `pcn`, is in the group `docker`, which is as good as root on that device.
- `pcn run --local`, and `pcn run --wait` without the hub, run your job on your own computer without the test
  that it reaches nothing at home. On Linux without the agent the rules for that are missing altogether.
- Someone who knows an invitation code while it is valid, and answers in place of the hub, can pull the
  new device into a network of their own ([setup](docs/setup.md#2-adding-devices)).

How it works: [architecture](docs/architecture.md), [signing](docs/signing.md).
