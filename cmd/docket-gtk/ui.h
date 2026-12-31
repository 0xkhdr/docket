#ifndef DOCKET_UI_H
#define DOCKET_UI_H

#include <stdint.h>

typedef struct DocketUI DocketUI;
enum {
    DOCKET_INIT, DOCKET_EDIT, DOCKET_SAVE, DOCKET_OPEN, DOCKET_RELOAD, DOCKET_CLOSE
};
int docket_run(uintptr_t handle);
void docket_title(DocketUI *, const char *);
void docket_id(DocketUI *, const char *);
void docket_body(DocketUI *, const char *);
void docket_status(DocketUI *, const char *);

#endif
