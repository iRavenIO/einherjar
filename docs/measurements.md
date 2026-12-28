# Measurements

`make bench` writes this page. No test depends on these numbers.

The largest profile that is allowed: instructions of 16 KiB, a base of 8 KiB and a person's layer of 4 KiB.

| What | Time for one |
|---|---|
| The merge and the plan, with the layers in memory | 0.018 ms |
| The same, with the three folders read and checked first | 1.177 ms |

- Machine: Intel(R) Xeon(R) 6975P-C, 4 processors, linux/amd64, go1.27.0
- Date: 28 December 2026
