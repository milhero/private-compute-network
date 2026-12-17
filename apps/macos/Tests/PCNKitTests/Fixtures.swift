import Foundation

/// Realistic samples of what the Go agent and hub send, including fields this
/// app ignores, nanosecond timestamps, `null` lists and omitted optional fields.
enum Fixtures {
    static let device = """
    {
      "name": "desktop-pc",
      "roles": ["agent", "client"],
      "tags": ["home", "gpu"],
      "os": "linux",
      "arch": "amd64",
      "runtime": "docker",
      "online": true,
      "paused": "after-job",
      "isolated": true,
      "blocked": "gaming",
      "limits": {"max_jobs": 3, "cpus": 16, "memory": 34359738368, "gpu": true},
      "load": {"cpu_percent": 87.5, "mem_free": 8589934592, "mem_total": 34359738368, "disk_free": 214748364800, "cache_used": 3221225472},
      "running": ["j-abcdefghij"],
      "version": "0.2.0",
      "last_seen": "2026-12-17T21:18:03.123456789+01:00",
      "wake": {"auto": false, "boot_time": "1m30s", "idle_off": "15m0s"},
      "future_field": {"nested": [1, 2, 3]}
    }
    """

    /// A device as a minimal agent reports it: everything optional left out.
    static let minimalDevice = """
    {"name": "vps", "roles": ["agent"], "online": false, "isolated": false,
     "limits": {"max_jobs": 1, "cpus": 2, "memory": 4294967296, "gpu": false},
     "load": {"cpu_percent": 0, "mem_free": 0, "mem_total": 0, "disk_free": 0, "cache_used": 0}}
    """

    static let runningJob = """
    {
      "id": "j-abcdefghij",
      "spec": {
        "project": "example",
        "name": "api-tests",
        "kind": "test",
        "toolbox": "node",
        "run": "pnpm install --frozen-lockfile && pnpm test",
        "timeout": "30m0s",
        "resources": {"cpus": 4, "memory": 6442450944},
        "services": {"db": {"image": "mariadb:10.11", "ready_timeout": "1m30s", "tmpfs": ["/var/lib/mysql"]}},
        "outputs": {"artifacts": ["coverage"], "reports": ["junit.xml"]},
        "secrets": ["NPM_TOKEN"],
        "locality": "anywhere",
        "network": "internet",
        "target_arch": "",
        "cache": ["pnpm"]
      },
      "state": "running",
      "device": "desktop-pc",
      "attempt": 1,
      "lease_gen": 4,
      "snapshot_blob": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
      "commit": "3f2c1ab",
      "dirty": true,
      "submitted_by": "macbook-pro",
      "created": "2026-12-17T21:10:00.5Z",
      "started": "2026-12-17T21:10:04Z"
    }
    """

    static let failedJob = """
    {
      "id": "j-zyxwvutsrq",
      "spec": {"project": "web", "name": "build", "kind": "build", "toolbox": "node", "run": "pnpm build",
               "timeout": "1h0m0s", "resources": {"cpus": 2, "memory": "4G"}, "outputs": {},
               "locality": "home", "network": "none", "target_arch": "arm64"},
      "state": "failed",
      "device": "vps",
      "attempt": 2,
      "lease_gen": 7,
      "submitted_by": "macbook-pro",
      "exit_code": 2,
      "error": "exit status 2",
      "created": "2026-12-17T20:00:00Z",
      "started": "2026-12-17T20:00:03.25Z",
      "finished": "2026-12-17T20:04:03.25Z"
    }
    """

    static let queuedJob = """
    {"id": "j-queued0001", "spec": {"project": "channel", "name": "render-intro", "kind": "video",
     "toolbox": "video", "run": "make render", "timeout": "2h0m0s", "resources": {"cpus": 8, "memory": 8589934592, "gpu": true},
     "outputs": {}, "locality": "home", "network": "none", "target_arch": ""},
     "state": "queued", "attempt": 0, "lease_gen": 0, "submitted_by": "macbook-pro",
     "created": "2026-12-17T21:20:00Z"}
    """

    static let localStatus = """
    {
      "device": "macbook-pro",
      "agent_version": "0.2.0",
      "hub_reachable": true,
      "paused": "",
      "blocked": "on battery",
      "power": "battery",
      "running": [\(runningJob)],
      "cache_used": 3400000000,
      "cache_limit": 21474836480
    }
    """

    /// What a freshly started agent without jobs sends: Go encodes an empty slice as null.
    static let idleLocalStatus = """
    {"device": "macbook-pro", "agent_version": "0.2.0", "hub_reachable": false, "paused": "now",
     "running": null, "cache_used": 0, "cache_limit": 0}
    """

    static let deviceEvent = """
    {"type": "device.updated", "at": "2026-12-17T21:18:03.000000001Z", "device": \(device)}
    """

    static let jobEvent = """
    {"type": "job.updated", "at": "2026-12-17T21:18:04Z", "job": \(failedJob)}
    """

    static let hubUnreachableError = """
    {"code": "hub_unreachable", "message": "dial tcp 10.0.0.2:7443: connect: no route to host"}
    """
}

extension String {
    var data: Data { Data(utf8) }
}
