// Local sampler for the user's Tomo or NSH process. No system-wide scan,
// process arguments, network, elevated privileges or persistent output.
// See docs/PERFORMANCE.md for the workload and how to interpret the numbers.
#include <errno.h>
#include <libproc.h>
#include <mach/mach_time.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/proc_info.h>
#include <sys/resource.h>
#include <time.h>

static int positive(const char *arg, int limit) {
    char *end;
    errno = 0;
    long n = strtol(arg, &end, 10);
    return !errno && *end == '\0' && n >= 1 && n <= limit ? (int)n : 0;
}

static int sample(pid_t pid, struct rusage_info_v4 *out) {
    return proc_pid_rusage(pid, RUSAGE_INFO_V4, (rusage_info_t *)out) == 0;
}

int main(int argc, char **argv) {
    int seconds = argc == 3 ? positive(argv[2], 3600) : 20;
    pid_t pid = argc >= 2 ? positive(argv[1], INT32_MAX) : 0;
    if (argc > 3 || !pid || !seconds) {
        fprintf(stderr, "Usage: %s TOMO_PID [seconds]\n", argv[0]);
        return 2;
    }
    char name[256] = {0};
    if (proc_name(pid, name, sizeof(name)) <= 0 ||
        (strcmp(name, "Tomo") && strcmp(name, "tomod") && strcmp(name, "nsh-macos-host"))) {
        fputs("Choose a running Tomo, tomod or nsh-macos-host process.\n", stderr);
        return 2;
    }

    struct rusage_info_v4 first, current;
    if (!sample(pid, &first)) {
        fputs("Process counters unavailable.\n", stderr);
        return 1;
    }
    uint64_t start = clock_gettime_nsec_np(CLOCK_MONOTONIC);
    double footprint = 0, peak = 0;
    for (int i = 0; i < seconds; ++i) {
        struct timespec remaining = {1, 0};
        while (nanosleep(&remaining, &remaining) == -1) {
            if (errno != EINTR) return 1;
        }
        if (!sample(pid, &current) || current.ri_proc_start_abstime != first.ri_proc_start_abstime) {
            fputs("Process exited or changed during measurement.\n", stderr);
            return 1;
        }
        double mib = current.ri_phys_footprint / 1048576.0;
        footprint += mib;
        if (mib > peak) peak = mib;
    }

    double elapsed = (clock_gettime_nsec_np(CLOCK_MONOTONIC) - start) / 1e9;
    mach_timebase_info_data_t timebase;
    if (mach_timebase_info(&timebase) || !timebase.denom) return 1;
    double ticks = (double)(current.ri_user_time - first.ri_user_time) +
                   (double)(current.ri_system_time - first.ri_system_time);
    double cpu = ticks * timebase.numer / timebase.denom / 1e9;
    printf("%s  %.2fs  CPU %.2f%% of one core  interrupt wakeups/s %.2f  "
           "footprint mean %.1f MiB  max sampled %.1f MiB\n",
           name, elapsed, 100 * cpu / elapsed,
           (current.ri_interrupt_wkups - first.ri_interrupt_wkups) / elapsed,
           footprint / seconds, peak);
    return 0;
}
