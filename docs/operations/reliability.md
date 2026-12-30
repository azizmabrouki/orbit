# Reliability

What happens when an application or a [part of the platform](#when-a-part-of-the-platform-fails)
fails, when the cluster is [without internet](#without-internet), or when its
[node stops without warning](#the-node-stops-without-warning): what users notice, what the
platform does without help, and how long it takes. **Unless a row or section says otherwise, every
number here was measured on the local cluster by causing the failure. Each failure was caused once, on
2026-12-30, so a time is one observation, not an average or a promise, unless several runs are named.**

Some of the outages were then made shorter
([pull request 104](https://github.com/azizmabrouki/orbit/pull/104)), and those failures were caused
again on the same day. ["Before" and "after"](#before-and-after-the-fixes) mean before and after
that change.

## Summary

One row for each kind of failure. A time is from the runs after the [fixes](#before-and-after-the-fixes)
where the failure was caused again; "not measured again" means that it was not. The sections have the
conditions of each test and what was not checked.

| Failure | Users notice | Repairs itself? | Time | Details |
|---|---|---|---|---|
| An application's pod dies, hangs, is deleted or runs out of memory | With 1 replica, errors until a container answers again. With 2: nothing when one pod is deleted, errors for 1.1 s when one process dies (1 run each, not measured again), errors for 10.6 s when both run out of memory | Yes | Without an answer, 1 replica: dead process 2.3 s (1 run); hung process 27.8, 34.8 and 30.1 s (3 runs); deleted pod 4.2 s (1 run, not measured again). 2 replicas out of memory: 10.6 s (1 run, not measured again) | [Application](#results-for-an-application) |
| A bad change to an application is merged | Nothing: the old pod keeps serving | No: revert the pull request | `Degraded` 14 min 24 s after the merge, healthy 9 s after the merge of the revert (1 run, not measured again) | [A bad change](#a-bad-change-through-git) |
| A part of the platform dies or hangs | Traefik: every address is down. Grafana: its dashboards answer `503`. No other request failed in these tests. No new application pod starts while [Kyverno is stopped](policies.md#while-kyverno-is-stopped) | A dead process: yes. Of the hangs, only these were tested: **Argo CD's controller and Alloy are not restarted, Redis not within 4 minutes** ([known limits](#known-limits)) | Traefik: 3.5, 3.0 and 2.4 s (3 runs). The 8 other parts in [this table](#the-process-dies), dead: 2.2 to 20.4 s, but 154.8 s until a change by hand was repaired after the repo server died (1 run each; only Redis was measured again: 2.4 s) | [Platform](#when-a-part-of-the-platform-fails). Measured elsewhere: [Kyverno](policies.md#while-kyverno-is-stopped), [Loki and Alloy](observability.md#when-lines-are-lost). Prometheus alone: not measured |
| No internet | Running applications: nothing. **A pod that is lost does not come back**: with 1 replica, every request fails until the internet is back | Yes, when the internet is back. After a longer time offline, a lost pod can then take [about a quarter of an hour](policies.md#when-the-signature-is-refused) | A deleted pod: 6 min 41 s without an answer. After the block: all Applications healthy after 2 min 36 s, [by luck](#when-the-internet-is-back) (1 run of 13 min 28 s, not measured again). The portal: 0 of 1096 requests failed in 7 min 30 s with only its pod cut off (1 run) | [Without internet](#without-internet) |
| The node stops without warning | **Every address is down** | **No: Docker did not start the node. Start it by hand.** Then the cluster comes back by itself | Applications answered 15 s after `docker start`, all pods were ready after 54 s (1 run, not measured again) | [Node](#the-node-stops-without-warning) |
| The cluster is lost | Every address is down (this failure was not caused) | No: create it again from Git and the age key. Metrics, logs and Argo CD's admin password are lost | From no cluster to everything healthy: 3 min 55 s (2026-12-29, 1 run) and 14 min 28 s (2026-12-30, slower downloads, 1 run). The installation changed after that and was not timed from no cluster again ([how long it takes](../deployment/bootstrap.md#how-long-it-takes)) | [Recovery steps](#if-the-datastore-is-damaged) |

## What to do

| You see | It is probably | Steps |
|---|---|---|
| Restarts, `Error`, `OOMKilled` or `StartError` in an application's pod, or its address answers `502` or `503` | Its process died, hung or ran out of memory | [An application](#what-to-do-when-an-application-fails) |
| `CrashLoopBackOff` in a new pod right after a merge | A bad change | [An application](#what-to-do-when-an-application-fails) |
| Every address closes the connection without an answer | The node is stopped (`docker ps -a` shows it), or Traefik is down | [The node](#what-to-do-when-the-node-was-killed), [Traefik](#what-to-do-in-the-platform) |
| Applications `Unknown` with `github.com` in the error, or `FailedCreate` with `lookup ghcr.io` | No internet | [Working offline](#working-offline) |
| Applications `Unknown` with `i/o timeout` | Argo CD's Redis hangs | [The platform](#what-to-do-in-the-platform) |
| Argo CD shows `Synced`, but changes are not applied; its controller is not Ready | The controller hangs | [The platform](#what-to-do-in-the-platform) |
| No new log lines in Grafana | Alloy hangs, or Loki is away or refuses lines | [Alloy](#what-to-do-in-the-platform), [Loki](observability.md#when-lines-are-lost) |
| A new SopsSecret is not decrypted | The SOPS operator | [The platform](#what-to-do-in-the-platform) |
| `FailedCreate` with `failed calling webhook` | Kyverno is down | [While Kyverno is stopped](policies.md#while-kyverno-is-stopped) |
| No address answers after a restart of the laptop, or of a stopped cluster | Docker or the cluster has not started yet | [After a restart of the laptop](../deployment/local-setup.md#after-a-restart-of-the-laptop) |
| The portal gave no answer to **Create application** or **Promote to prod** | The portal was restarted during the request | [Known limits](#known-limits) |
| The node runs, but the API does not answer, or logs report damaged data | The datastore or other stored data may be damaged | [Read the logs first](#what-to-do-when-the-node-was-killed) (step 5), then [a new cluster](#if-the-datastore-is-damaged) |

## Known limits

- **Argo CD's controller and Alloy are not restarted when they hang**: they have no liveness probe.
  While the controller hangs, Argo CD and the portal still show `Synced` and `Healthy`
  ([what was measured](#the-process-hangs), [what to do](#what-to-do-in-the-platform)).
- **A Redis of Argo CD that hangs is not restarted within 4 minutes** (2 runs). Argo CD came right
  by itself when Redis continued ([what was measured](#the-process-hangs)).
- **A pod whose liveness probe failed gets only 5 s to stop.** An application that is only too slow,
  not hung, is killed before its open requests finish
  ([chart](../../helm/orbit-app/README.md#what-the-chart-renders)).
- **A restart of the portal can cut off a creation or a promotion that is still running.** The
  portal's requests to GitHub for one of them can take 25 s (10 s for the token, 15 s for the pull
  request). A portal that is told to stop [serves for 5 s more, then waits at most 10 s](../../apps/orbit-portal/README.md#shutdown)
  for requests in flight. Before you try again, look for the pull request on GitHub. Sending the form again opens no
  second pull request while the branch exists. A branch
  `portal/create-app/<name>` or `portal/promote/<name>` without one can be left: open the pull request
  from it, or delete it. This comes from the values in the code; it was not caused or measured.

## Results for an application

| Failure | Users notice | The platform does | Time | Caused by |
|---|---|---|---|---|
| The process dies, 1 replica | 31 of 500 requests failed (`502`, then `503`) | Restarts the container in the same pod | 3.2 s without an answer. The pod was Ready after 1.1 s. Caused again after the fixes, once: 2.3 s | `SIGKILL` to the process |
| The process hangs, 1 replica | After: 277, 347 and 300 of 752 requests failed: no answer for 3 s at first, then `503` at once. Before: 564 of 850 | After, three runs: takes the pod out after 12 to 17 s, decides to restart it after 22 to 29 s, waits the grace period of 5 s, then restarts it. Before, one run: out after 14 s, restart decided after 26 s, a grace period of 30 s | **After: 27.8, 34.8 and 30.1 s** without an answer. Before: 56.5 s | `SIGSTOP` to the process |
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
- **A process that hangs costs much more than one that dies**: about half a minute instead of two
  or three seconds. It was almost a minute before, and more than half of that was the grace period
  of 30 s, which a hanging process cannot use. After a failed liveness probe it is 5 s now. The
  rest is the time that the probes need to be sure.
- **A pod that is Ready does not always get requests at once.** With one replica, about 2 s
  passed between the two after the killed process and after the deleted pod, but only 0.2 s after
  the hang before the fixes ([the likely cause](#two-results-that-were-not-expected)).
- **Short failures leave little to see** ([below](#what-shows-it)).

### Before and after the fixes

| What was changed | Failure | Before | After |
|---|---|---|---|
| The grace period after a failed liveness probe: 5 s instead of 30 s | An application hangs, 1 replica | 56.5 s without an answer (1 run) | 27.8, 34.8 and 30.1 s (3 runs) |
| Traefik's readiness probe: every second instead of every 10 s | Traefik's process dies | 11.8 s without an answer (1 run) | 3.5, 3.0 and 2.4 s (3 runs) |
| Redis of Argo CD: a liveness and a readiness probe instead of none | Redis hangs | Not restarted in 170 s and 255 s (2 runs) | **Not restarted in 240 s either (2 runs)** ([why](#the-process-hangs)) |
| The same | Redis's process dies | 2.7 s until a manual change was repaired (1 run) | 2.4 s (1 run): in this run, the new probes did not make the crash longer |
| The portal's `git-sync` tries again for ever, instead of stopping after 5 failures | The portal cannot reach GitHub | 16 of 808 requests failed in 13 min 28 s without internet: away for 3 s after 5 minutes and for 15 s after 9 minutes (1 run) | 0 of 1096 failed in 7 min 30 s, no restart (1 run, [with only the portal cut off](#without-internet)) |
| The SOPS operator uses the image that is on the node, instead of asking the registry at every start | The operator's pod is replaced | It asked the registry | It did not: `already present on machine`. The five Secrets were not created anew: they kept their names and UIDs (1 run). Their contents were not compared. Not tried without internet |

The change itself replaced every pod concerned, prod included, during 15 minutes with 5 requests per
second each to orbit-demo in dev and prod: 0 of 4500 failed in each. In the 10 minutes after it
without a failure, the new probes of Traefik and Redis failed 0 times and restarted nothing.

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

## A restart of the portal

A restart is not a failure, and users should not notice it. Until 2026-12-30 they did: the portal
stopped at once when Kubernetes told it to, while Traefik still sent it requests. Since
[pull request 96](https://github.com/azizmabrouki/orbit/pull/96) it answers for 5 more seconds
before it stops, as orbit-demo does.

| Version | Failed requests in three runs | From the first to the last failed request |
|---|---|---|
| Before (`65f57a8`) | 50 of 1642, 55 of 1606, 52 of 1605: `502` or no answer | 2.0 to 2.1 s |
| After (`1bd791b`) | 0 of 1668, 0 of 1606, 0 of 1607 | |

This was measured in another way than the rest of the page: `orbit-portal-dev` with 1 replica, 50
requests per second to `/healthz` through the Gateway, each on a new connection, and a limit of
5 s for each answer. `kubectl rollout restart` came 5 s after the first request, and the requests
went on until 20 s after the rollout. Requests that change something (`POST`) and connections that
stay open were not measured.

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
| The process hangs (57 s before, 28 to 35 s after the fixes) | `Progressing` until it ended, never `Degraded` | Before: `Progressing` after 15 s, `0 of 1` ready after 25 s, 5xx answers after 46 s; `0 of 1` was still shown 18 s after the end. After: `Progressing` after 13 to 17 s in all three runs, but `0 of 1` in only one of them, until 26 s after the end, and 5xx answers in only one, after the end | Down, one restart, 5xx answers (before). After: `Error` under **Last stop** |
| The pod is deleted (4 s) | `Progressing` for 0.5 s | No change of status or replicas | 5xx answers; the status stays healthy |
| Out of memory (11 s) | Not measured: that copy was not deployed by Argo CD | Not measured, for the same reason | Down, 4 restarts, 5xx answers |
| A bad change (12 min on the cluster) | `Progressing`, then `Degraded` after 10 minutes | The same as Argo CD, and always `1 of 1` ready | 7 restarts; the status stays healthy, no 5xx answers |

- Prometheus reads its targets every 30 s, so a failure that is shorter can fall between two
  readings. The restarts and the 5xx answers are counters, and stay visible.
- **Requests that the client gives up are not 5xx answers.** While the process hung, users got
  nothing for the first 12 to 17 s and the share of 5xx answers was 0.
- **`OOMKilled` is in the pod's status, not in the events.** Since the fixes, the Application
  dashboard shows that status under **Last stop**. The events said `BackOff`, and once `Failed`
  with `cannot start a stopped process`, but never that memory was the reason. The memory graph
  did not reach the limit either: its highest value was 4.06 of 4.5 MiB.
- **A limit that is too low to start does not say `OOMKilled` at all**, but `StartError` with exit
  code 128 and `cannot start a stopped process`. The kernel's log says it:
  `journalctl -k | grep 'Killed process'`.
- **`StartError` does not prove that the application never ran.** With 4.5 MiB, one container
  served, was `OOMKilled`, and got a `StartError` at its next start. That replaced `OOMKilled` as
  the last state in the pod's status.

## What to do when an application fails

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
grace period of 5 s. Only the events tell it from a crash: they say `Liveness probe failed`.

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

## When a part of the platform fails

One process of the platform at a time was killed or stopped, while orbit-demo in dev and prod got
5 requests per second each. The same loop also asked the portal and Grafana once per second.
**Only the loss of Traefik reached the applications' users.** In every other test, 0 requests to
the applications and the portal failed.

### The process dies

Kubernetes started every container again within 2 s, by the start time in the pod's status. What
took longer was mostly the wait for its readiness probe. For the SOPS operator it was a lease, and
for the repo server Argo CD's next comparison ([why](#not-expected-in-the-platform)).

| Component | Users notice | What does not work meanwhile | Time until it worked again |
|---|---|---|---|
| Traefik | **Every address is down**: 53 of 230 requests to prod failed, 54 of 230 to dev, and the portal and Grafana with them. The connection closes without an answer. After the fixes: 11, 9 and 6 of 152 to prod, 12, 10 and 7 of 152 to dev | Everything behind the Gateway | Before: 11.8 s. **After, three runs: 3.5, 3.0 and 2.4 s.** The container ran again after 0.6 to 1.2 s |
| CoreDNS | Nothing | Looking up names: one lookup of the test was lost. No component logged a failed lookup, in all the logs that Loki has of that minute | 2.2 s |
| SOPS operator | Nothing. The Secrets stay as they are | A new or changed SopsSecret is not decrypted | 20.4 s until a changed one was applied. The pod was Ready after 12.0 s |
| Argo CD's controller | Nothing | Argo CD compares and repairs nothing | 3.4 s until a manual change was repaired |
| Argo CD's repo server | Nothing | Argo CD cannot read Git | Ready after 11.8 s, but a manual change was repaired only after 154.8 s ([why](#not-expected-in-the-platform)) |
| Argo CD's Redis | Nothing | Argo CD's cache is empty | 2.7 s until a manual change was repaired. After the fixes, once: 2.4 s |
| Grafana | Nothing in the applications; `grafana.localhost` answers `503` | The dashboards | 13.0 s |
| kube-state-metrics | Nothing. The portal and the dashboards did not change | The numbers of replicas and restarts are not updated | 11.3 s. No reading of Prometheus was missed; one every 30 s, so it can happen |
| metrics-server | Nothing | `kubectl top` | 17.7 s |

"A manual change" is `orbit-demo` in dev scaled to 2 by hand right after the failure. With
everything healthy, Argo CD repaired it in 0.8 s. How long a change from Git waits was not
measured. It arrives with the next comparison that works. Argo CD is set to make one every 2 to 3
minutes, but the real time between two comparisons of an Application was longer: 3 min 22 s in the
median and 4 min 40 s at most, in the two hours before these tests (536 times, from the
controller's log).

Measured before, and not repeated: [Kyverno](policies.md#while-kyverno-is-stopped), and
[Loki and Alloy](observability.md#when-lines-are-lost). Not measured: Prometheus and the API
server alone. Both stop with the node
([The node stops without warning](#the-node-stops-without-warning)).

### The process hangs

Argo CD's controller and Alloy have no liveness probe
([Known violations](policies.md#known-violations)), so nothing restarts them when they hang. Redis
had none either before the fixes. Each was stopped with `SIGSTOP`, and continued later. **None was
restarted**, and no user of an application noticed.

| Component | What does not work meanwhile | What shows it | What does not show it | After the process continued |
|---|---|---|---|---|
| Argo CD's controller, 241 s | Nothing is compared, repaired or deployed. A manual change stayed the whole time | The pod is `0/1` after 29 s, with an `Unhealthy` event. Prometheus has no numbers about Applications any more | **Argo CD and the portal: `Synced` and `Healthy` for every Application the whole time**, `argocd` included | The manual change was repaired after 0.8 s |
| Argo CD's Redis before the fixes, 170 s and 255 s | Comparisons fail, so nothing is repaired or deployed | Little. The controller's log: `Failed to save cluster info: i/o timeout` after 12 to 15 s, then every 20 s. In the first run, the Application with the manual change turned `OutOfSync` after 40 s, and stayed so. In the second, without a change, the first Application turned `Unknown` after 250 s | The pod: `1/1`, no event. Argo CD and the portal: `Synced` and `Healthy` for every other Application | The manual change was repaired after 33 s. `root` was `Degraded` for a short time ([why](#not-expected-in-the-platform)) |
| Argo CD's Redis with the new probes, 240 s twice | Comparisons fail for most Applications. A manual change made 8 s after the stop was still repaired, 71 s and 66 s later | The same line in the controller's log, after 19 s and 13 s, then about every 20 s. One `Unhealthy` event after 2 min 20 s. In the second run, `root` turned `Unknown` and `Degraded` after 206 s, and two more Applications `Unknown` within 21 s after that | The pod: `1/1` and no restart. In the first run, every Application but the changed one stayed `Synced` and `Healthy` | All Applications were `Synced` and `Healthy` after 2 min 42 s and 3 min 48 s, without a step by hand |
| Alloy, 89 s | No new log line reaches Loki | The pod is `0/1` after 21 s, and Argo CD shows `alloy` as `Progressing` | Grafana: the logs only stop | Ready after 1.4 s. **No line was lost and none was stored twice**: 600 of 600 in dev and in prod |

What Argo CD, the portal and the dashboards show was read from the Kubernetes API, the portal's
answers and Prometheus. Nobody looked at Argo CD's UI or at the Platform dashboard during a hang.
Since the fixes, the Platform dashboard has the panel **Argo CD's application controller**, which
is there to show when the controller is away.

**Redis's new liveness probe was expected to restart it after 105 to 125 s, and did not within
240 s.** The probe is a command in the container, `redis-cli ping`, with a limit of 15 s. A stopped
Redis accepts the connection and never answers, so `redis-cli` waits. According to the node's log,
the probe did not end after its 15 s, but only after about 2 min 15 s: the first failure was counted
139 s and 138 s after the stop. Kubernetes restarts after 5 failures in a row. At that pace it
would do so **after about 12 minutes; that is a calculation and was not seen**, because the test
continued the process after 4 minutes. The likely reason is that the node's container runtime ends
the probe's shell, but then waits for the `redis-cli` that the shell had started. **This stays a
known limit**: Argo CD's chart (10.20.4) has settings for the timing of this probe, but none for its
command or for a time limit inside the command.

A readiness probe makes a hang visible, but only a liveness probe ends it, and a probe that is a
command can itself hang. There are no alerts on the cluster, so the owner sees a hang only by
looking.

### Not expected in the platform

- **Traefik was back after 0.7 s and still down for 11.8 s.** Its readiness probe ran every 10 s,
  and until the first one that succeeds after the start, Kubernetes sends it nothing. It runs every
  second now, and Traefik was down for 2.4 to 3.5 s.
- **The SOPS operator was Ready 7.6 s before it could work.** Only the operator that holds the
  lease works, and the new process waited until the lease of the dead one had expired.
- **The SOPS operator asked the registry for its image at every start** (`imagePullPolicy:
  Always`, the only container on the cluster that did), so it probably could not start without the
  registry. Since the fixes it uses the image that is on the node (`IfNotPresent`). A start
  without the registry was tried neither before nor after.
- **After the repo server's failure, Argo CD said `Synced` for two and a half minutes although the
  cluster was not what Git says.** The comparison that the manual change started failed, because
  the repo server was away. Argo CD ignores such an error for the first 3 minutes (its default),
  keeps the old status, and tries again only at the next regular comparison. For the same reason
  it took 250 s until the hanging Redis turned an Application `Unknown`.
- **After both hangs of Redis before the fixes, `root` was `Degraded`**, for 14 s and for about
  100 s, although Redis worked again. The ApplicationSet controller had failed to read Git through
  the cache, and tried again exactly 3 minutes later. `root` was `Healthy` then. With the new probes
  it happened in one of two runs, until 92 s after Redis continued. The cause is likely the same:
  the controller's log has the same failure, and `root` was `Healthy` 3 minutes after it. No
  Application was lost.
- **After the second hang before the fixes, `gateway-api` stayed `Unknown` for about 5 minutes.**
  The hanging Redis had caused it, but it lasted that long because the connection to the internet
  was slow at that time: Argo CD could not read its repository on GitHub in time. The slow
  connection did not make the time of `root` longer: that failure came before it, and the next try
  worked.
- **The restarted controller did not compare every Application at once.** It repaired the one that
  had changed, and compared the others when their time had come.

### What to do in the platform

First look for a pod that is not Ready or has restarted:

```sh
kubectl --context k3d-orbit get pods --all-namespaces --no-headers \
  | awk '{split($3, ready, "/"); if (ready[1] != ready[2] || $5 > 0) print}'
```

| Component | What to do |
|---|---|
| Traefik | Wait 5 s. If every address is still down, read `kubectl --context k3d-orbit -n traefik describe pod` |
| CoreDNS | Nothing |
| SOPS operator | Wait half a minute before you look at a SopsSecret. `ErrImagePull` or `ImagePullBackOff`: the image is not on the node and the registry is out of reach; the existing Secrets still work |
| Argo CD's controller | Killed: nothing. Not Ready for more than a minute: it hangs, and what Argo CD and the portal show is old. Replace the pod (below) |
| Argo CD's repo server | Do not trust `Synced` for the next 5 minutes, or choose **Refresh** in [the UI](../deployment/bootstrap.md#reaching-the-ui) |
| Argo CD's Redis | Killed: nothing. A hang shows late, and is probably ended only after about 12 minutes: look for an `Unhealthy` event of its pod, or in the controller's log (below), above all when Applications turn `Unknown` with `i/o timeout`. If it is there, replace Redis's pod. `root` can be `Degraded` for 3 minutes afterwards |
| Alloy | Not Ready for more than a minute: it hangs. Replace the pod (below). The lines wait on the node, but it keeps only 50 MiB for each container, so a long hang can lose some ([Logs](observability.md#when-lines-are-lost)). That was not tried |
| Grafana, kube-state-metrics, metrics-server | Wait 20 s |

When Redis hangs, the controller cannot reach it and says so every 20 s:

```sh
kubectl --context k3d-orbit -n argocd logs argocd-application-controller-0 --since=2m \
  | grep 'Failed to save cluster info: i/o timeout'
```

The controller logged that line in both long hangs of Redis before the fixes, and at no other time
in the three hours around them. It also did in both hangs after the fixes, and at no other time in
the 70 minutes around those. It took 12 to 19 s to appear. The time of the last comparison
(`status.reconciledAt`) is not a sign: Argo CD renews it also when an Application turns `Unknown`.

To replace a pod that hangs, delete it. This was tried once for each of the three, 20 to 40 s
after the process was stopped, and no request failed:

```sh
kubectl --context k3d-orbit -n argocd delete pod -l app.kubernetes.io/name=argocd-application-controller
kubectl --context k3d-orbit -n argocd delete pod -l app.kubernetes.io/name=argocd-redis
kubectl --context k3d-orbit -n monitoring delete pod -l app.kubernetes.io/name=alloy
```

Redis's new pod was Ready after 0.8 s. That was before the fixes, without a readiness probe, and was
not measured again. The controller's and Alloy's took 41 to 42 s: a process that hangs does not end
when it is asked to, so Kubernetes waits the grace period of 30 s first. Do not
use `kubectl rollout restart` for the controller: its StatefulSet waits for a pod to be Ready
before it replaces it, so it can wait forever.

## Without internet

On 2026-12-30 the cluster was cut off from the internet for 13 min 28 s, once. The laptop, the
traffic inside the cluster and the addresses under `localhost` stayed as they were. orbit-demo in
dev and prod got 5 requests per second each, the portal and Grafana one per second each.

**The applications keep running, but a pod that is lost does not come back before the internet does.**

In that test the portal was away again and again, and longer each time. Since the fixes, a missing
GitHub does not stop it. This was measured in another way: only the portal's pod was cut off from
the internet ([how](#repeat-it)), once, for 7 min 30 s. **0 of 1096 requests failed.** `git-sync` failed 8 times, once a
minute, and was not restarted. The rest of this section is the test before the fixes; it was not
repeated.

| Failure | Users notice | The platform does | Time | Caused by |
|---|---|---|---|---|
| Nothing else fails | Nothing in the applications: 0 of 4039 requests to prod failed. The portal was away twice: 16 of 808 requests failed (`503`) | Before the fixes: the portal's `git-sync` container stops after 5 failed downloads in a row, and is started again. Until it runs, the portal gets no requests. Kubernetes waits longer before each new start | The portal was away for 3 s after 5 minutes, and for 15 s after 9 minutes. After the fixes: never away in 7 min 30 s | The block alone |
| The process dies, 1 replica | 15 requests failed (`502`, then `503`) | Restarts the container in the same pod. The image is already on the node | 3.2 s without an answer, the same as with internet | `SIGKILL` to the process, 71 s after the block began |
| The pod is deleted, 1 replica | **Every request failed until the internet was back**: 2004 of them (`503`) | Tries to create a new pod again and again. Kyverno refuses each one, because it cannot look up the image ([why](policies.md#without-a-network)) | 6 min 41 s without an answer | `kubectl delete pod`, 7 minutes after the block began |
| A manual change in the first minute | Nothing | Argo CD repairs it, as with internet | About 1 s | dev scaled to 2, 33 s after the block began |
| A manual change later | Nothing | **Argo CD does not repair it, and still shows `Synced`** | Not repaired within 61 s, then taken back by hand | dev scaled to 2, 5 min 46 s after the block began |

### What shows that the internet is gone

| Where | What it shows |
|---|---|
| Argo CD | Nothing for 5 minutes. Then one Application after the other turns `Unknown`: the first after 5 min 16 s, the last of the 15 after 10 minutes. Their health stays `Healthy`, except for `root`, which was `Degraded`, and for the application with the lost pod, which was `Progressing`. The condition is a `ComparisonError` with `github.com` in it |
| Events of the application | For a missing pod: `FailedCreate` with `failed to resolve digest for image` and `dial tcp: lookup ghcr.io`. For the portal: `BackOff` for the container `git-sync` before the fixes. Now nothing; only the log of `git-sync` says `error syncing repo, will retry` |
| Portal | The same status as Argo CD, and `0 of 1` for the lost pod. **The "Create application" button stayed, and `/api/self-service` said `ready`, during the whole test**, although GitHub was out of reach. According to the code (`apps/orbit-portal/github.go`), the portal keeps its GitHub token until 5 minutes before the token expires, and a token lasts an hour. So this can last at most about 55 minutes after the token was requested, and can also end soon after the internet goes. Then the status is `unavailable` ([GitHub access](../../apps/orbit-portal/README.md#github-access)); that was not seen. What a form does offline was not checked |
| Prometheus and Loki | They work as before: all 18 targets were up, and Loki had the lines of every namespace. Prometheus had 0 available replicas for the lost pod |
| Grafana | It answered all 808 requests. The dashboards were not looked at |

What Argo CD shows was read from the Kubernetes API, not in its UI. Not checked: more than 14
minutes offline, a restart of the node or of a part of the platform while offline, and an internet
connection that is only slow.

### When the internet is back

| What | Time after the end of the block |
|---|---|
| The first Application is `Synced` again | 1 s |
| The lost pod runs, and its address answers | 6.5 s and 8.7 s |
| All 15 Applications are `Synced` and `Healthy` | 2 min 36 s. `root` was the last one |

**The lost pod came back that fast by luck.** Kubernetes waits longer after each refusal. The last
wait was 2 min 52 s long and happened to end 6 s after the block. After a longer time offline, it
can be [about a quarter of an hour](policies.md#when-the-signature-is-refused).

### Working offline

Before:

- Look that every Application is `Synced` and `Healthy`, and that no pod is missing:

  ```sh
  kubectl --context k3d-orbit -n argocd get applications
  kubectl --context k3d-orbit get deployments --all-namespaces
  ```

- Merge nothing shortly before. A new version that has not started yet does not start offline.

While offline:

- Do not delete a pod, restart a Deployment or scale one up. A new pod with an Orbit image is
  refused, and an application with 1 replica then does not answer.
- Do not restart Kyverno, the node or the cluster ([why](policies.md#without-a-network)).
- Do not restart the SOPS operator without need. It should start offline, because it no longer
  [asks the registry for its image](#not-expected-in-the-platform), but that was not tested.
- Do not trust `Synced` in the first 10 minutes. Take manual changes back yourself.
- Do not send the portal's forms: they need GitHub.
- `Unknown` with `Healthy` needs no action. `root` as `Degraded` needs none either: it could not
  read Git, and became `Healthy` by itself after the block. For another Application that is
  `Degraded`, look at its pods and events.
- The portal keeps answering, with the last copy of the repository that it has. Do not restart it:
  `git-sync` needs GitHub for its first copy.

When the internet is back:

- Wait 5 minutes, then look at the Applications and Deployments again. Nothing had to be started
  by hand.
- The portal should read the repository again within about a minute, or up to about 3 if an attempt
  hangs ([why](../../helm/orbit-app/README.md#git-sync-sidecar-gitsyncenabled)). This was not measured.
- If a pod is still missing, read the events. The next try can take a quarter of an hour:

  ```sh
  kubectl --context k3d-orbit get events --all-namespaces --field-selector reason=FailedCreate
  ```

The commands of the block are in [Repeat it](#repeat-it).

## The node stops without warning

On 2026-12-30 the cluster's only node was stopped with `docker kill`, once, and started again
after 67 s. Nothing in it could finish its work first. orbit-demo in dev and prod got 5 requests
per second each, hello-orbit, the portal and Grafana one per second each.

**After the start the cluster came back without a step by hand, and no loss or damage was found in
the stored data that was compared. But the node had to be started by hand: Docker did not do it.**

| Failure | Users notice | The platform does | Time | Caused by |
|---|---|---|---|---|
| The node is killed | **Every address is down** until the node is started: the connection closes without an answer | Nothing. In the minute that it was watched, Docker did not start the node again, in spite of its restart policy `unless-stopped` ([why](#why-docker-did-not-start-the-node)) | Until someone starts it | `docker kill` |
| The node is started again | First closed connections and a few `503`, then answers. Later, 11 more requests failed ([below](#not-expected-after-the-start)) | Starts the containers again **in the same pods** | The applications and the portal answered after 15 s, Grafana after 23 s, and all pods were ready after 54 s | `docker start`, 67 s later |

This is the outage as the users saw it. The time without an answer counts from the kill to the first
good answer, so it includes the 67 s that the node was down:

| Address | Requests per second | Failed requests | Time without an answer |
|---|---|---|---|
| orbit-demo in prod | 5 | 402 of 1234 | 79.6 s |
| orbit-demo in dev | 5 | 407 of 1234 | 80.6 s |
| hello-orbit | 1 | 81 of 247 | 81.4 s |
| The portal | 1 | 81 of 247 | 81.4 s |
| Grafana | 1 | 90 of 247 | 89.4 s |

The failed requests include the [11 later ones](#not-expected-after-the-start).

### Why Docker did not start the node

Probably because Docker treats `docker kill` as a stop by hand. Its documentation says that a
container that was stopped by hand is not started again under `unless-stopped`, not even when Docker
itself restarts ([Docker's restart policies](https://docs.docker.com/engine/containers/start-containers-automatically/)).
It does not name `docker kill`. So expect that a killed node also stays down after a restart of the
laptop, until `docker start`. That was not tested.

### Compared with an orderly stop

The [orderly stop](../deployment/local-setup.md#after-a-restart-of-the-laptop) was measured on the
same day with `k3d cluster stop` and `k3d cluster start`. Both columns are one run, and count from
the start command:

| After the start | Killed | Orderly stop |
|---|---|---|
| The node is ready | 8 s (the kubelet's own report) | 13 s |
| Kyverno is ready | 27 s | about 35 s |
| Grafana answers | 23 s | 25 s |
| All applications answer | **15 s** | **59 s** |
| All pods are ready | 54 s. Loki was the last one | Not recorded |
| Every Application is `Healthy` | 39 s, but [do not trust it that early](#what-shows-that-the-node-was-killed) | 3 min 18 s |
| The pods | The same 25, each container restarted once | New ones |

**The hard stop recovered faster because the pods were not deleted.** `k3d cluster stop` deletes
them, so the new ones wait until Kyverno can check their signature. After the kill, the pods still
existed, and starting a container again in an existing pod needs no such check. That is no
reason to prefer it: an orderly stop gives the datastore, Prometheus and Loki the chance to finish
their writes.

### What was lost

| What | Lost |
|---|---|
| Kubernetes objects | None. All 814 objects from before the stop were there afterwards. So was a ConfigMap created 5 s before the kill. All kept their UID, except for one lease that the API server created anew |
| Metrics | The time without the node. Each target has a gap of 93 to 136 s; normal is 30 s. Prometheus replayed its write-ahead log in 0.4 s and reported no damage |
| Log lines of orbit-demo | None. Every line in the files on the node, from 30 s before the kill, is in Loki too. The last one was written about 1 ms before the kill. The other applications were not compared |
| Requests | All of them until the applications answered again, and [11 more](#not-expected-after-the-start) about 40 s later |

A search of the logs of K3s, Prometheus and Loki found no sign of damaged data. The data itself
was not checked any further.

**One run does not prove that the data always survive.** And `docker kill` is not a loss of power:
the laptop's kernel keeps running and still writes to the disk what the killed processes had
handed to it. When the laptop itself loses power or crashes, that part can be lost. This was not
tried.

### What shows that the node was killed

| Where | What it shows |
|---|---|
| Docker | The container `k3d-orbit-server-0` is `exited`, with the exit code 137. The load balancer, `k3d-orbit-serverlb`, keeps running, so the addresses still accept a connection and then close it |
| `kubectl` | An error while the node is down. **In the first seconds after the start, it shows the state from before the stop**: the node as `Ready` and every pod as running, before one of them ran |
| Pods, afterwards | One more restart for every container, with the exit code 255 and the reason `Unknown` |
| Argo CD | All 15 Applications stayed `Synced`. Only `alloy` changed, to `Progressing` for 7 s. The others kept `Healthy` from before the stop, even while their pods were not ready: the controller itself was ready only after 24 s |
| Prometheus | Only a gap in the metrics. No alert could report the outage: Orbit has no alert rules, and Alertmanager is off. **Until about 5 minutes after the stop, it counted most targets twice** (34 instead of 18), because the pods have new addresses and nothing marked the old ones as gone |

### Not expected after the start

**51 to 54 s after the start, when everything had already answered, 11 requests failed**: 5 each to
dev and prod, and 1 to Grafana. In the same seconds, 34 other requests were answered. The load
balancer's log says `upstream timed out` while it connected to the node: it waits 2 s, then closes
the connection. Why the node did not accept these connections was not found. It did not happen again in the
minute and a half that followed.

### What to do when the node was killed

1. Look at the node's container. `docker ps` lists only running ones, so use `-a`:

   ```sh
   docker ps -a --filter name=k3d-orbit
   ```

2. If the node is `Exited`, start it:

   ```sh
   docker start k3d-orbit-server-0
   ```

3. Send a real request to each address. This does not depend on a state from before the stop. Every
   line must end with `200`, and Grafana's with `302`, its redirect to the login:

   ```sh
   for host in orbit-demo.dev orbit-demo.prod hello-orbit.dev orbit-portal.dev grafana; do
     echo "$host $(curl -s -o /dev/null -m 5 -w '%{http_code}' "http://$host.localhost/")"
   done
   ```

4. Wait about 5 minutes. Until then, Argo CD can show a `Healthy` from before the stop, and
   Prometheus counts targets twice. Then every pod must be ready and every Application `Synced` and
   `Healthy`:

   ```sh
   kubectl --context k3d-orbit get pods --all-namespaces
   kubectl --context k3d-orbit -n argocd get applications
   ```

5. **If the API does not answer, or a pod or an Application stays unhealthy, read the logs before
   you do anything else.** The first command is for the node, the other two are for a pod (here
   Loki's):

   ```sh
   docker logs --tail 100 k3d-orbit-server-0
   kubectl --context k3d-orbit -n monitoring describe pod loki-0
   kubectl --context k3d-orbit -n monitoring logs loki-0 -c loki
   ```

6. Look for damaged data in the logs of K3s, Prometheus and Loki:

   ```sh
   docker logs --since "$(docker inspect -f '{{.State.StartedAt}}' k3d-orbit-server-0)" k3d-orbit-server-0 2>&1 | grep -iE 'corrupt|malformed|disk image'
   kubectl --context k3d-orbit -n monitoring logs prometheus-kube-prometheus-stack-prometheus-0 -c prometheus | grep -iE 'corrupt|WAL replay completed'
   kubectl --context k3d-orbit -n monitoring logs loki-0 -c loki | grep -iE 'corrupt|level=error'
   ```

   Eight minutes after the start, the first command printed nothing. The other two printed one line
   each, and both are harmless: `WAL replay completed` from Prometheus, and
   `error getting ingester clients` with `empty ring` from Loki, which it also logged at its first
   start.

   If Prometheus or Loki restarted again after the node's start, the reason is in the log of the
   container before: add `--previous` after `logs`. If the node itself restarted again, leave out
   `--since` and its value.

**Read a match before you act on it. It is not by itself a reason to delete the cluster**, and no
match is no proof that the data are whole.

#### If the datastore is damaged

There is no backup to restore: Orbit makes none. The way back is a new cluster from Git. **It loses
all metrics and logs, and Argo CD's admin password.** It was not needed here, so it was not tried
after a hard stop. Keep this order, from the root of the repository:

1. **Check that the [age key](../deployment/secrets.md#the-age-key) file is on the laptop and is the
   right one.** Deleting the cluster also deletes the copy of the key in it. This prints only the
   result, never the key:

   ```sh
   key_file=${SOPS_AGE_KEY_FILE:-${XDG_CONFIG_HOME:-$HOME/.config}/sops/age/keys.txt}
   public=$(age-keygen -y "$key_file" 2>/dev/null)
   [ -n "$public" ] && grep -qF "$public" .sops.yaml && echo "key matches" || echo "STOP: do not delete the cluster"
   ```

   If it does not say `key matches`, restore the file
   [from its backup](../deployment/secrets.md#backing-it-up) first. **Never generate a new key to get
   past an error**: it cannot decrypt the secrets in Git.

2. Delete the cluster with `infrastructure/scripts/cluster-delete.sh`. `cluster-create.sh` and
   `bootstrap.sh` keep a cluster that exists, so without this step the damaged one stays.

3. Create the cluster and the platform with `infrastructure/scripts/bootstrap.sh`. It needs the
   internet ([Bootstrap](../deployment/bootstrap.md)). `cluster-create.sh` alone gives only an empty
   cluster.

#### Not checked

A loss of power, a crash of the laptop, a node that is killed while the cluster is
[without internet](#without-internet) or while an application is being deployed, and whether
Docker starts the node when its main process ends by itself instead of by `docker kill`.

The command of the stop is in [Repeat it](#repeat-it).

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

A stopped process is replaced after about half a minute. To end the failure earlier, send `-CONT`
to the same process. **After a restart, `$pid` is no longer valid**: the container has a new
process, and the node can give the old number to another one. Run the three commands above again
before you send another signal.

**A part of the platform dies or hangs.** Find its process with the same three commands, with the
namespace and the container of this table:

| Component | Namespace | Container |
|---|---|---|
| Traefik | `traefik` | `traefik` |
| CoreDNS | `kube-system` | `coredns` |
| SOPS operator | `sops-secrets-operator` | `sops-secrets-operator` |
| Argo CD | `argocd` | `application-controller`, `repo-server` or `redis` |
| Grafana, kube-state-metrics | `monitoring` | `grafana` or `kube-state-metrics` |
| metrics-server | `kube-system` | `metrics-server` |
| Alloy | `monitoring` | `alloy` |

**Only for the controller and the repo server, take one more step.** They run under `tini`, so
`$pid` is now the number of `tini`, and a signal to it does not stop them. This sets `$pid` to the
child and prints its command, which must be `argocd-application-controller` or
`argocd-repo-server`, without `tini`:

```sh
pid=$(docker exec k3d-orbit-server-0 cat "/proc/$pid/task/$pid/children" | awk '{print $1}')
docker exec k3d-orbit-server-0 sh -c "tr '\0' ' ' < /proc/$pid/cmdline"
```

**Nothing restarts the controller or Alloy when they hang, and Redis only after about 12 minutes,
if at all.** So start the way back before you stop one of them. The node then continues it after 4
minutes, whatever happens to your terminal:

```sh
docker exec -d k3d-orbit-server-0 sh -c "sleep 240; kill -CONT $pid"
docker exec k3d-orbit-server-0 kill -STOP "$pid"
```

Before the next failure, wait until all Applications are `Synced` and `Healthy`. After Redis that
can take 5 minutes.

**No internet.** The block is one table of firewall rules inside the node. It does not touch the
laptop. First start the way back: the node removes the table after 20 minutes, whatever happens
to your terminal.

```sh
docker exec -d k3d-orbit-server-0 sh -c "sleep 1200; nft delete table inet orbit_offline"
```

`docker exec -d` does not report an error, so look that the timer runs. This must print a line with
`sleep 1200`:

```sh
docker exec k3d-orbit-server-0 ps -o pid,args | grep "[s]leep 1200"
```

Then add the table. If that fails, start the timer again before the next try; the first timer can
then end the block early. Except for name lookups, the rules reject only IPv4. That is enough
because the k3d network has no IPv6. `172.19.0.1` and `172.19.0.0/16` are the gateway and the
network that `docker network inspect k3d-orbit` shows. Change them if yours are different:

```sh
docker exec -i k3d-orbit-server-0 nft -f - <<'EOF'
table inet orbit_offline {
  chain names {
    ct original ip daddr 172.19.0.1 meta l4proto { tcp, udp } ct original proto-dst 53 reject
  }
  chain outside {
    jump names
    oifname != "eth0" accept
    ip daddr { 10.42.0.0/16, 10.43.0.0/16, 172.19.0.0/16 } accept
    meta nfproto ipv4 reject with icmp net-unreachable
  }
  chain input { type filter hook input priority -10; policy accept; jump names; }
  chain forward { type filter hook forward priority -10; policy accept; jump outside; }
  chain output { type filter hook output priority -10; policy accept; jump outside; }
}
EOF
```

The first two commands must end with an error now, and the third one must still print an address.
In the first seconds the second one can also print an old address, from the cluster's cache:

```sh
docker exec k3d-orbit-server-0 nslookup github.com
kubectl --context k3d-orbit -n traefik exec deploy/traefik -- nslookup github.com
kubectl --context k3d-orbit -n traefik exec deploy/traefik -- nslookup kubernetes.default.svc.cluster.local
```

These lookups prove the block for names only. So also try an address of GitHub, from the node and
from a pod. The first command must say `Network unreachable`; without the block it also ends with an
error, but a different one (`not an http or ftp url`). The second one must print `blocked`:

```sh
docker exec k3d-orbit-server-0 wget -T 5 -O /dev/null http://140.82.121.4/
kubectl --context k3d-orbit -n traefik exec deploy/traefik -- nc -w 4 140.82.121.4 443 </dev/null && echo open || echo blocked
```

To end the block earlier, delete the table. The second command must not list `orbit_offline` any
more:

```sh
docker exec k3d-orbit-server-0 nft delete table inet orbit_offline
docker exec k3d-orbit-server-0 nft list tables
```

The timer still runs until its 20 minutes are over. Do not start a second block before that,
because the old timer would end it too early.

**No internet for the portal only.** The rest of the cluster keeps its connection. The way back is
the same, here after 9 minutes. The last command must print a line with `sleep 540`:

```sh
docker exec -d k3d-orbit-server-0 sh -c "sleep 540; nft delete table inet orbit_portal_offline"
docker exec k3d-orbit-server-0 ps -o pid,args | grep "[s]leep 540"
```

Then block the address of the portal's pod. The first line must print one IPv4 address:

```sh
ip=$(kubectl --context k3d-orbit -n orbit-portal-dev get pods -o jsonpath='{.items[*].status.podIP}'); echo "$ip"
docker exec -i k3d-orbit-server-0 nft -f - <<EOF
table inet orbit_portal_offline {
  chain forward {
    type filter hook forward priority -10; policy accept;
    ip saddr $ip ip daddr != { 10.42.0.0/16, 10.43.0.0/16, 172.19.0.0/16 } reject with icmp net-unreachable
  }
}
EOF
```

`git-sync` must log `error syncing repo, will retry` within about a minute. The block holds only for
this pod: a new one has another address, so do not replace the pod meanwhile. To end the block
earlier, delete the table. Here too, the old timer keeps running:

```sh
kubectl --context k3d-orbit -n orbit-portal-dev logs deploy/orbit-portal -c git-sync --since=2m
docker exec k3d-orbit-server-0 nft delete table inet orbit_portal_offline
```

**The node stops without warning.** **Warning: this can damage the cluster's data beyond repair.**
Nothing gets the time to finish its writes, and there is no backup. In the one test no damage was
found, which is no promise for the next time. To only stop the cluster, use
`k3d cluster stop orbit`. Before the kill, make sure of all of these:

- **Prod may go down too.** Every address does, not only dev.
- You can lose the cluster's metrics and logs.
- The age key file is on the laptop and is the right one: the check is step 1 of
  [If the datastore is damaged](#if-the-datastore-is-damaged). Without it you cannot create the
  cluster again.
- The internet works. The portal's `git-sync` needs it to start, and so does a new cluster.
- No deployment is running, and every Application is `Synced` and `Healthy`.

```sh
docker kill k3d-orbit-server-0
```

Every address is down now, and stays down until you start the node:

```sh
docker start k3d-orbit-server-0
```

Then follow [What to do when the node was killed](#what-to-do-when-the-node-was-killed), from
step 3.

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
