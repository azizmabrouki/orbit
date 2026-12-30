# Reliability

What happens when an application fails: what its users notice, what the platform does without
help, and how long it takes. Every number here was measured on the local cluster by causing the
failure. **Each failure was caused once, on 2026-12-30, so a time is one observation, not an
average or a promise.**

## Results

| Failure | Users notice | The platform does | Time | Caused by |
|---|---|---|---|---|
| The process dies, 1 replica | 31 of 500 requests failed (`502`, then `503`) | Restarts the container in the same pod | 3.2 s without an answer. The pod was Ready after 1.1 s | `SIGKILL` to the process |
| The process hangs, 1 replica | 564 of 850 requests failed: no answer for 3 s at first, then `503` at once | Takes the pod out after 14 s, decides to restart it after 26 s, waits the grace period of 30 s, then restarts it | 56.5 s without an answer | `SIGSTOP` to the process |
| The pod is deleted, 1 replica | 41 of 280 requests failed (`503`) | Creates a new pod | 4.2 s without an answer. The new pod was Ready after 2.1 s | `kubectl delete pod` |
| The process dies in one of 2 replicas | 11 of 400 requests failed (`502`): every second one, for 1.1 s | Restarts the container; the other pod answers | Never without an answer for more than 0.1 s | `SIGKILL` to one process |
| One of 2 pods is deleted | Nothing: 0 of 360 requests failed | Creates a new pod; the other one answers | The new pod was Ready after 1.8 s | `kubectl delete pod` |
| Out of memory under load, 2 replicas | 227 of 900 requests failed (`502`, then `503`) | Restarts both containers, the second time after a pause of 10 s | 10.6 s without an answer | A limit of 4.5 MiB and 100 clients at the same time |
| The memory limit is too low to start, 2 replicas | Nothing: 0 of 1300 requests failed | Tries the new pod again and again, and keeps the old ones | Until the limit is corrected | A limit of 4 MiB, then 3 MiB |
| A bad change is merged, 1 replica | Nothing: 0 of 6032 requests failed, the rollback included | Tries the new pod again and again, and keeps the old one ([more](#a-bad-change-through-git)) | `Degraded` 14 min 24 s after the merge; healthy 9 s after the merge of the revert | An invalid value in `env/dev.yaml` |

"Without an answer" is the longest time between two good answers.

What to take from it:

- **Two replicas help when one pod fails, not when both have the same problem.** An orderly loss
  of one pod costs nothing, a crash costs a second of errors in every second request. The load
  that used up the memory of one pod did the same to the other within 0.02 s.
- **A process that hangs costs much more than one that dies**: almost a minute instead of three
  seconds. More than half of it is the grace period, which a hanging process cannot use.
- **A pod that is Ready does not always get requests at once.** With one replica, about 2 s
  passed between the two after the killed process and after the deleted pod, but only 0.2 s after
  the hang ([the likely cause](#two-results-that-were-not-expected)).
- **Short failures leave little to see** ([below](#what-shows-it)).

## How it was measured

- orbit-demo `65f57a8`, size `small` (128 MiB limit), with the probes and the shutdown of the
  [chart](../../helm/orbit-app/README.md). Rows with 1 replica: `orbit-demo-dev`. Rows with 2
  replicas: the same chart and image in a namespace of their own, deleted afterwards.
- Requests to the application's hostname through the Gateway, each on a new connection, at a
  fixed rate that does not wait for the answers: 10 per second with 1 replica, 20 per second with
  2, and 5 per second for the bad change. A request failed when its answer was not `200` or did
  not come within 3 s.
- The times of the platform come from the pods' status and events.
- For the memory, the limit was lowered in steps. orbit-demo uses about 4 MiB: it started and
  served with 8, 6, 5 and 4.5 MiB, and did not start with 4 MiB. The 900 requests of that row
  were sent beside the load that caused the failure.

## A bad change through Git

An invalid value, `SHUTDOWN_DRAIN: "soon"`, was merged to orbit-demo's `env/dev.yaml`
([pull request](https://github.com/azizmabrouki/orbit/pull/97)). CI accepted it: the value is a
valid string, and only the application knows that it must be a duration. **Users noticed
nothing: 0 of 6032 requests failed**, because the old pod stays until a new one is Ready.

| After the merge | What happened |
|---|---|
| 4 min 22 s | Argo CD saw the commit and applied it. It showed `Synced` and `Progressing`, and so did the portal |
| 4 min 25 s | The new pod's application stopped for the first time, with exit code 1. After its second stop the pod was in `CrashLoopBackOff` |
| 14 min 24 s | Argo CD and the portal showed `Degraded`: the Deployment gives a new version 10 minutes (`progressDeadlineSeconds`) |

During those 10 minutes, only the pod shows the problem. The portal still says that 1 of 1
replicas is ready, which is true for the old pod. The reason is in the new pod's log:

```text
"msg":"invalid configuration","error":"SHUTDOWN_DRAIN \"soon\": must be a duration of 0 or more, such as 5s"
```

**The rollback** was the revert of that pull request, as in
[Promote to prod and roll back](../deployment/applications.md#promote-to-prod-and-roll-back).
Argo CD saw it 8 s after the merge and was `Healthy` 1 s later: the old pod had never stopped, so
only the broken one had to go.

The 8 s are luck. Argo CD is set to compare each application with Git every 2 to 3 minutes (120 s
plus up to 60 s), and the bad change waited longer than that, 4 min 22 s. Argo CD's logs show why:
it did compare orbit-demo-dev 1 min 52 s after the merge, but still with the previous commit. It
fetched the new one from Git 12 s later, and orbit-demo-dev had to wait for its next comparison.

## Two results that were not expected

**A crash of one of two processes was expected to cost a few errors for much less than a second.
It cost 1.1 s of them.** Traefik sends a request to every pod that Kubernetes lists as ready, and
does not try the other pod when the connection fails. The dead container was still listed for
1.03 s, until the node reported that it had ended. The last error came 0.03 s after that. An
orderly deletion takes the pod off the list first, so it cost nothing.

The likely cause of the 2 s without requests for a pod that is Ready is how Traefik reads the
same list. After a change, it waits 2 s before it takes the next one (`providersThrottleDuration`,
whose default Orbit keeps). When a process dies, "not ready" and "ready again" are 0.1 s apart, so
the second one would have to wait. After the hang, the last change was 42 s old, and the pod got
requests 0.2 s after it was Ready. The times fit, but no run with another value has proven it.

**A limit that is too low was expected to end in `OOMKilled`, with the old pods still serving.**
Two things were different:

- With 4 MiB or less, the kernel killed the container's start process (`runc`), before the
  application ran. So Kubernetes reports a container that could not start, not one that ran out
  of memory. The kernel's log on the host has the real reason.
- With 4.5 MiB, the application started, became Ready and served. A rollout only waits for that,
  so the old pods were gone when the load came. The two pods shared the load, and the kernel
  killed both processes within 0.02 s.

## What shows it

| Failure | Argo CD | Portal | Application dashboard |
|---|---|---|---|
| The process dies (3 s) | `Progressing` for 0.1 s | No change | One restart; the status stays healthy |
| The process hangs (57 s) | `Progressing` until it ended, never `Degraded` | `Progressing` after 15 s, `0 of 1` ready after 25 s, 5xx answers after 46 s. `0 of 1` was still shown 18 s after the end | Down, one restart, 5xx answers |
| The pod is deleted (4 s) | `Progressing` for 0.5 s | No change of status or replicas | 5xx answers; the status stays healthy |
| Out of memory (11 s) | Not measured: that copy was not deployed by Argo CD | Not measured, for the same reason | Down, 4 restarts, 5xx answers |
| A bad change (12 min on the cluster) | `Progressing`, then `Degraded` after 10 minutes | The same as Argo CD, and always `1 of 1` ready | 7 restarts; the status stays healthy, no 5xx answers |

- Prometheus reads its targets every 30 s, so a failure that is shorter can fall between two
  readings. The restarts and the 5xx answers are counters, and stay visible.
- **Requests that the client gives up are not 5xx answers.** While the process hung, users got
  nothing for the first 14 s and the share of 5xx answers was 0.
- **`OOMKilled` is in the pod's status, not in the events.** The events said `BackOff`, and once
  `Failed` with `cannot start a stopped process`, but never that memory was the reason. The
  memory graph did not reach the limit either: its highest value was 4.06 of 4.5 MiB.
- **A limit that is too low to start does not say `OOMKilled` at all**, but `StartError` with exit
  code 128 and `cannot start a stopped process`. The kernel's log says it:
  `journalctl -k | grep 'Killed process'`.
- **`StartError` does not prove that the application never ran.** With 4.5 MiB, one container
  served, was `OOMKilled`, and got a `StartError` at its next start. That replaced `OOMKilled` as
  the last state in the pod's status.

## What to do

First look at the pods and why their containers ended:

```sh
kubectl --context k3d-orbit -n <app>-<env> get pods
kubectl --context k3d-orbit -n <app>-<env> get pods -o json | jq -r '.items[]
  | .metadata.name as $pod | .status.containerStatuses[]?
  | "\($pod) restarts=\(.restartCount) last=\(.lastState.terminated.reason) exit=\(.lastState.terminated.exitCode)"'
```

Then look at the events, before you use the first row of the table:

```sh
kubectl --context k3d-orbit -n <app>-<env> get events --sort-by=.lastTimestamp
```

**A process that hung also ends with `Error` and exit code 137**, because it is killed after the
grace period. Only the events tell it from a crash: they say `Liveness probe failed`.

| You see | What to do |
|---|---|
| `Error` with exit code 137, one restart, and no `Liveness probe failed` in the events | Nothing at once: the platform restarted it. Read the logs before the restart (`logs --previous`); if it comes again, look for what kills the process |
| Restarts, and `Unhealthy` events with `Liveness probe failed`; the exit code can be 137 too | The process hung or was too slow. The platform restarts it; the cause is in the application. The logs before the restart show what it did last |
| A pod is gone and a new one runs | Nothing |
| `OOMKilled` | The application needs more than its limit. Look at its memory on the dashboard, then choose a larger `resources.size` in `orbit.yaml` or `env/<env>.yaml` with a pull request, or find the leak |
| `CrashLoopBackOff` in a new pod, right after a merge, while the old pod runs | Revert the pull request; do not wait for `Degraded`. The new pod's log has the reason |
| `StartError`, exit code 128, in a new pod right after a change of the limit | The limit is too low to start. Take the change back |
| `StartError`, exit code 128, in a pod that has served before | Probably out of memory: look in the kernel's log as above, then do the same as for `OOMKilled` |

Run 2 replicas in prod: with one, users noticed every failure of the running pod.

## Repeat it

Use dev, one failure at a time, and wait until everything is healthy before the next one. Send
requests in one terminal:

```sh
while sleep 0.2; do
  echo "$(date +%T.%N) $(curl -s -o /dev/null -m 3 -w '%{http_code}' http://orbit-demo.dev.localhost/)"
done
```

This loop waits for each answer, so it counts fewer failed requests than the table when the
process hangs. The gap is the same. Watch the pods in a second terminal:

```sh
kubectl --context k3d-orbit -n orbit-demo-dev get pods -w
```

**A pod is lost:**

```sh
kubectl --context k3d-orbit -n orbit-demo-dev delete pod -l app.kubernetes.io/name=orbit-demo --wait=false
```

**The process dies or hangs.** The image has no shell, so the signal is sent from the node. First
find the process:

```sh
id=$(docker exec k3d-orbit-server-0 crictl ps -q \
  --label io.kubernetes.pod.namespace=orbit-demo-dev --label io.kubernetes.container.name=app)
pid=$(docker exec k3d-orbit-server-0 crictl inspect "$id" | jq .info.pid)
docker exec k3d-orbit-server-0 sh -c "tr '\0' ' ' < /proc/$pid/cmdline"
```

The last line must print the application's command. Then send one of the two:

```sh
docker exec k3d-orbit-server-0 kill -KILL "$pid"
docker exec k3d-orbit-server-0 kill -STOP "$pid"
```

A stopped process is replaced after about a minute. To end the failure earlier, send `-CONT` to
the same process. **After a restart, `$pid` is no longer valid**: the container has a new process,
and the node can give the old number to another one. Run the three commands above again before you
send another signal.

**A bad change.** Add `SHUTDOWN_DRAIN: "soon"` under `env` in
`gitops/apps/orbit-demo/env/dev.yaml` with a pull request and merge it. When Argo CD shows
`Degraded`, revert it with a second one:

```sh
gh pr revert <number>
```

**Two replicas.** Dev has one, so these rows use a copy of orbit-demo in a namespace of its own,
which Argo CD does not know. Run this from the root of the repository:

```sh
kubectl --context k3d-orbit create namespace reliability-demo
helm template reliability helm/orbit-app -n reliability-demo \
  -f gitops/apps/orbit-demo/orbit.yaml -f gitops/apps/orbit-demo/env/prod.yaml \
  --set name=reliability --set environment=prod --set secrets.keys=null \
  | kubectl --context k3d-orbit apply -f -
kubectl --context k3d-orbit -n reliability-demo rollout status deployment/reliability
```

`secrets.keys=null` leaves out orbit-demo's secret, which does not exist there. Send the requests
to `http://reliability.prod.localhost/`. The table's rows were measured with 20 requests per
second; the loop above sends 5 at most, so fewer of them fail.

To kill one of the two processes, find it with the commands above, with two changes: the
namespace `reliability-demo`, and `| head -n 1` after `crictl ps`, which now prints two
containers. To delete one of the two pods:

```sh
kubectl --context k3d-orbit -n reliability-demo delete --wait=false \
  "$(kubectl --context k3d-orbit -n reliability-demo get pods -o name | head -n 1)"
```

**The memory limit**, in the same namespace. Do not try it in `orbit-demo-dev`: Argo CD undoes a
limit that is changed by hand. With 4 MiB, the new pod cannot start and the old ones stay:

```sh
kubectl --context k3d-orbit -n reliability-demo set resources deployment/reliability \
  --requests=memory=4Mi --limits=memory=4Mi
```

With 4.5 MiB, the application starts. Wait until both pods are replaced:

```sh
kubectl --context k3d-orbit -n reliability-demo set resources deployment/reliability \
  --requests=memory=4608Ki --limits=memory=4608Ki
kubectl --context k3d-orbit -n reliability-demo rollout status deployment/reliability
```

Then send the load, 100 clients for 10 s, while the loop runs in the other terminal. It prints
how often each answer came:

```sh
python3 - <<'EOF'
import collections, http.client, threading, time

end, answers = time.time() + 10, collections.Counter()

def client():
    while time.time() < end:
        try:
            c = http.client.HTTPConnection("127.0.0.1", 80, timeout=3)
            c.request("GET", "/", headers={"Host": "reliability.prod.localhost"})
            r = c.getresponse()
            r.read()
            answers[r.status] += 1
            c.close()
        except Exception as e:
            answers[type(e).__name__] += 1
        time.sleep(0.05)

clients = [threading.Thread(target=client) for _ in range(100)]
for c in clients: c.start()
for c in clients: c.join()
print(dict(answers))
EOF
```

Delete the copy at the end:

```sh
kubectl --context k3d-orbit delete namespace reliability-demo
```
