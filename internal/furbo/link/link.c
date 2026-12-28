// furbo-link fetches picture and sound of one Furbo through ThroughTek's library, of which only
// the binary exists. It therefore runs as a process of its own that can read nothing of Doggofon:
// no files, no environment, and on newer kernels it cannot send signals to other processes either.
// It can use the network, which it needs for the camera.
//
// stdin:  five lines: license key of the library, uid, account, access token, device token
//         after that every 't' gives a treat; the end of stdin ends the link
// stdout: frames: 1 byte 'V' or 'A', 8 bytes arrival in ms, 4 bytes length, then the data
//         'T' with one byte is the answer to a treat, 0 for yes
// stderr: one line saying why it ended
//
// The protocol was worked out by the Furbo Bridge (MIT), see NOTICE.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <linux/landlock.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/prctl.h>
#include <sys/syscall.h>
#include <time.h>
#include <unistd.h>

enum { VIDEO_START = 0x1FF, VIDEO_STOP = 0x2FF, AUDIO_START = 0x300, AUDIO_STOP = 0x301, SET_DEVICE_TOKEN = 2347, TREAT = 2321 };
enum { NOT_READY = -20012, INCOMPLETE = -20013, LOST = -20014 };
enum { FULL_HD = 1, FRAME_MAX = 2 << 20 };

struct start_in {
  uint32_t size, session;
  uint8_t channel;
  uint32_t timeout;
  const char *account, *token;
  int32_t resend;
  uint32_t security, auth;
  int32_t sync;
};
struct start_out {
  uint32_t size, server_type;
  int32_t resend, two_way, sync;
  uint32_t security;
};

static struct {
  int (*license)(const char *);
  int (*init)(uint16_t);
  int (*av_init)(int);
  int (*session_id)(void);
  int (*connect)(const char *, int);
  int (*close)(int);
  int (*start)(struct start_in *, struct start_out *);
  void (*stop)(int);
  void (*max_buffer)(unsigned);
  int (*send)(int, unsigned, const void *, int);
  int (*receive)(int, unsigned *, void *, int, unsigned);
  int (*video)(int, void *, int, int *, int *, void *, int, int *, unsigned *);
  int (*audio)(int, void *, int, void *, int, unsigned *);
} sdk;

static volatile sig_atomic_t ending;
static void end(int s) { (void)s; ending = 1; }

static void fail(const char *what, int code) {
  fprintf(stderr, "%s %d\n", what, code);
  _exit(1);
}

static uint64_t now(void) {
  struct timespec t;
  clock_gettime(CLOCK_MONOTONIC, &t);
  return (uint64_t)t.tv_sec * 1000 + t.tv_nsec / 1000000;
}

static void rest(int ms) {
  struct timespec t = {ms / 1000, (ms % 1000) * 1000000L};
  nanosleep(&t, NULL);
}

static void allow(int rules, const char *path, uint64_t access) {
  struct landlock_path_beneath_attr a = {.allowed_access = access, .parent_fd = open(path, O_PATH | O_CLOEXEC)};
  if (a.parent_fd < 0) return;  // not every system has every folder
  if (syscall(SYS_landlock_add_rule, rules, LANDLOCK_RULE_PATH_BENEATH, &a, 0)) fail("sandbox", errno);
  close(a.parent_fd);
}

// sandbox leaves only what loading a library and finding an address needs. Without it nothing starts.
static void sandbox(const char *library) {
  int abi = syscall(SYS_landlock_create_ruleset, NULL, 0, LANDLOCK_CREATE_RULESET_VERSION);
  if (abi < 1) fail("sandbox", errno);
  // As in linux/landlock.h, which may be older here than the kernel.
  struct { uint64_t files, network, scoped; } all = {.files = (1ULL << (abi >= 5 ? 16 : abi >= 3 ? 15 : abi == 2 ? 14 : 13)) - 1, .scoped = 1 << 1 /* signals */};
  int rules = syscall(SYS_landlock_create_ruleset, &all, abi >= 6 ? sizeof all : sizeof all.files, 0);
  if (rules < 0) fail("sandbox", errno);
  const uint64_t file = LANDLOCK_ACCESS_FS_READ_FILE, folder = file | LANDLOCK_ACCESS_FS_READ_DIR;
  allow(rules, "/usr/lib", folder);
  allow(rules, "/lib", folder);
  allow(rules, "/lib64", folder);
  allow(rules, "/etc/ld.so.cache", file);
  allow(rules, "/etc/resolv.conf", file);
  allow(rules, "/etc/hosts", file);
  allow(rules, "/etc/nsswitch.conf", file);
  allow(rules, "/dev/urandom", file);
  allow(rules, library, file);
  if (prctl(PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) || syscall(SYS_landlock_restrict_self, rules, 0)) fail("sandbox", errno);
  close(rules);
}

static void *find(void *lib, const char *name) {
  void *f = dlsym(lib, name);
  if (!f) fail(name, 0);
  return f;
}

static void load(const char *library) {
  void *lib = dlopen(library, RTLD_NOW | RTLD_GLOBAL);
  if (!lib) fail("library", 0);
  sdk.license = find(lib, "TUTK_SDK_Set_License_Key");
  sdk.init = find(lib, "IOTC_Initialize2");
  sdk.av_init = find(lib, "avInitialize");
  sdk.session_id = find(lib, "IOTC_Get_SessionID");
  sdk.connect = find(lib, "IOTC_Connect_ByUID_Parallel");
  sdk.close = find(lib, "IOTC_Session_Close");
  sdk.start = find(lib, "avClientStartEx");
  sdk.stop = find(lib, "avClientStop");
  sdk.max_buffer = find(lib, "avClientSetMaxBufSize");
  sdk.send = find(lib, "avSendIOCtrl");
  sdk.receive = find(lib, "avRecvIOCtrl");
  sdk.video = find(lib, "avRecvFrameData2");
  sdk.audio = find(lib, "avRecvAudioData");
}

static void put(char kind, const void *data, uint32_t size) {
  unsigned char head[13] = {kind};
  uint64_t t = now();
  for (int i = 0; i < 8; i++) head[1 + i] = t >> (56 - 8 * i);
  for (int i = 0; i < 4; i++) head[9 + i] = size >> (24 - 8 * i);
  if (fwrite(head, sizeof head, 1, stdout) != 1 || fwrite(data, size, 1, stdout) != 1 || fflush(stdout)) ending = 1;
}

static void answers(int av, int wait) {
  char data[4096];
  unsigned op;
  int size;
  uint64_t until = now() + wait;
  do {
    while ((size = sdk.receive(av, &op, data, sizeof data, 0)) >= 0)
      if (op == TREAT + 1 && size > 0) put('T', data, 1);
    if (wait) rest(20);
  } while (now() < until && !ending);
}

// orders reads what Doggofon wants. Every treat is sent once, whatever happens.
static void orders(int av) {
  char c;
  ssize_t n = read(0, &c, 1);
  if (n == 0 || (n < 0 && errno != EAGAIN && errno != EINTR)) ending = 1;
  if (n != 1 || c != 't') return;
  int32_t none = 0;
  char failed = 1;
  if (sdk.send(av, TREAT, &none, 4) < 0) put('T', &failed, 1);
}

static void line(char *to, size_t size) {
  // Byte by byte, so that nothing of a later order gets lost in a buffer.
  size_t n = 0;
  char c = 0;
  while (read(0, &c, 1) == 1 && c != '\n')
    if (n + 1 < size) to[n++] = c;
    else fail("input", 1);
  if (c != '\n') fail("input", 0);
  to[n] = 0;
}

int main(int argc, char **argv) {
  if (argc != 2) fail("usage: furbo-link <library>", 0);
  prctl(PR_SET_PDEATHSIG, SIGKILL);
  sandbox(argv[1]);
  signal(SIGPIPE, SIG_IGN);
  signal(SIGTERM, end);
  signal(SIGINT, end);

  char license[512], uid[64], account[256], token[1024], device[1024];
  line(license, sizeof license);
  line(uid, sizeof uid);
  line(account, sizeof account);
  line(token, sizeof token);
  line(device, sizeof device);

  // The library writes its own messages to stdout, where the frames go.
  int frames = dup(1);
  dup2(2, 1);
  stdout = fdopen(frames, "wb");
  load(argv[1]);

  int r = sdk.license(license);
  if (r < 0) fail("license", r);
  srand(now() ^ getpid());
  if ((r = sdk.init(10000 + rand() % 10000)) < 0) fail("init", r);
  if ((r = sdk.av_init(2)) < 0) fail("av_init", r);
  int session = sdk.session_id();
  if (session < 0) fail("session", session);
  if ((session = sdk.connect(uid, session)) < 0) fail("connect", session);

  struct start_in in = {.size = sizeof in, .session = session, .timeout = 15, .account = account, .token = token, .resend = 1};
  struct start_out out = {.size = sizeof out};
  int av = sdk.start(&in, &out);
  if (av < 0) {
    sdk.close(session);
    fail("start", av);
  }
  sdk.max_buffer(10 << 20);
  if (*device) {
    sdk.send(av, SET_DEVICE_TOKEN, device, strlen(device) + 1);
    answers(av, 1000);
  }
  // After an unclean end the camera still serves the one before and would send nothing.
  int32_t none = 0, quality = FULL_HD;
  sdk.send(av, VIDEO_STOP, &none, 4);
  rest(500);
  if ((r = sdk.send(av, VIDEO_START, &quality, 4)) < 0) fail("video", r);
  sdk.send(av, AUDIO_START, &none, 4);

  char *data = malloc(FRAME_MAX);
  if (!data) fail("memory", 0);
  fcntl(0, F_SETFL, fcntl(0, F_GETFL) | O_NONBLOCK);
  uint64_t asked = now();
  while (!ending) {
    char info[64], head[64];
    int size = 0, expected = 0, info_size = 0, quiet = 1;
    unsigned number = 0;
    r = sdk.video(av, data, FRAME_MAX, &size, &expected, info, 40, &info_size, &number);
    if (r >= 0) {
      if (size <= 0) size = r;
      if (size > 0) put('V', data, size);
      quiet = 0;
    } else if (r != NOT_READY && r != INCOMPLETE && r != LOST) {
      fprintf(stderr, "stream %d\n", r);
      break;
    }
    r = sdk.audio(av, data, FRAME_MAX, head, 16, &number);
    if (r > 0) {
      put('A', data, r);
      quiet = 0;
    }
    if (now() - asked > 200) {
      answers(av, 0);
      asked = now();
    }
    orders(av);
    if (quiet) rest(5);
  }
  sdk.send(av, AUDIO_STOP, &none, 4);
  sdk.send(av, VIDEO_STOP, &none, 4);
  sdk.stop(av);
  sdk.close(session);
  _exit(0);
}
