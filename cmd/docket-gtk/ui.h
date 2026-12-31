#ifndef DOCKET_UI_H
#define DOCKET_UI_H

#include <stdint.h>

typedef struct DocketUI DocketUI;
enum {
    DOCKET_INIT, DOCKET_EDIT, DOCKET_SAVE, DOCKET_OPEN, DOCKET_RELOAD, DOCKET_CLOSE,
    DOCKET_BROWSE, DOCKET_SEARCH
};
int docket_run(uintptr_t handle);
void docket_title(DocketUI *, const char *);
void docket_id(DocketUI *, const char *);
void docket_body(DocketUI *, const char *);
void docket_status(DocketUI *, const char *);
void docket_enable_note(DocketUI *);
void docket_clear_rows(DocketUI *);
void docket_add_row(DocketUI *, const char *, const char *);
void docket_navigation_status(DocketUI *, const char *);

#endif
