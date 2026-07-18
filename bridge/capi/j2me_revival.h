#ifndef J2ME_REVIVAL_H
#define J2ME_REVIVAL_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

uint64_t j2me_create(void);
void j2me_destroy(uint64_t handle);
int j2me_load_path(uint64_t handle, const char *path);
int j2me_start(uint64_t handle);
int j2me_pause(uint64_t handle);
int j2me_resume(uint64_t handle);
int j2me_stop(uint64_t handle);
int j2me_reset(uint64_t handle);
int j2me_key(uint64_t handle, int key, int pressed);
int j2me_pointer(uint64_t handle, int x, int y, int action);
int j2me_state(uint64_t handle);
int j2me_copy_frame(uint64_t handle, uint8_t *destination, int capacity,
                    int *width, int *height, int *stride, uint64_t *sequence);
int j2me_game_name(uint64_t handle, char *destination, int capacity);
int j2me_last_error(uint64_t handle, char *destination, int capacity);
void *j2me_alloc(int size);
void j2me_free(void *pointer);

#ifdef __cplusplus
}
#endif

#endif
