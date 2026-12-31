//go:build gtk && cgo && linux

#include <gtk/gtk.h>
#include "_cgo_export.h"
#include "ui.h"

#if !GTK_CHECK_VERSION(4, 10, 0)
#error "docket-gtk requires GTK 4.10 or newer"
#endif

struct DocketUI {
    uintptr_t handle;
    GtkWindow *window;
    GtkEntry *id;
    GtkEntry *query;
    GtkBox *rows;
    GtkLabel *navigation_status;
    GtkWidget *view;
    GtkWidget *save_button;
    GtkWidget *reload_button;
    GtkTextBuffer *buffer;
    GtkLabel *status;
    gboolean rendering;
    gboolean confirming;
    int pending;
    char *target;
};

void docket_title(DocketUI *ui, const char *text) {
    gtk_window_set_title(ui->window, text);
}

void docket_id(DocketUI *ui, const char *text) {
    gtk_editable_set_text(GTK_EDITABLE(ui->id), text);
}

void docket_body(DocketUI *ui, const char *text) {
    ui->rendering = TRUE;
    gtk_text_buffer_set_enable_undo(ui->buffer, FALSE);
    gtk_text_buffer_set_text(ui->buffer, text, -1);
    gtk_text_buffer_set_enable_undo(ui->buffer, TRUE);
    GtkTextIter start;
    gtk_text_buffer_get_start_iter(ui->buffer, &start);
    gtk_text_buffer_place_cursor(ui->buffer, &start);
    ui->rendering = FALSE;
}

void docket_status(DocketUI *ui, const char *text) {
    gtk_label_set_text(ui->status, text);
}

void docket_enable_note(DocketUI *ui) {
    gtk_widget_set_sensitive(ui->view, TRUE);
    gtk_widget_set_sensitive(ui->save_button, TRUE);
    gtk_widget_set_sensitive(ui->reload_button, TRUE);
}

void docket_clear_rows(DocketUI *ui) {
    GtkWidget *child;
    while ((child = gtk_widget_get_first_child(GTK_WIDGET(ui->rows))))
        gtk_box_remove(ui->rows, child);
}

void docket_navigation_status(DocketUI *ui, const char *text) {
    gtk_label_set_text(ui->navigation_status, text);
}

static void changed(GtkTextBuffer *buffer, DocketUI *ui) {
    if (ui->rendering)
        return;
    GtkTextIter start, end;
    gtk_text_buffer_get_bounds(buffer, &start, &end);
    char *text = gtk_text_buffer_get_text(buffer, &start, &end, TRUE);
    docketAction(ui->handle, ui, DOCKET_EDIT, text, 0);
    g_free(text);
}

static void response(GObject *dialog, GAsyncResult *result, gpointer data) {
    DocketUI *ui = data;
    int action = ui->pending;
    char *target = g_steal_pointer(&ui->target);
    ui->confirming = FALSE;
    if (gtk_alert_dialog_choose_finish(GTK_ALERT_DIALOG(dialog), result, NULL) == 1) {
        docketAction(ui->handle, ui, action, target, 1);
        if (action == DOCKET_CLOSE)
            gtk_window_destroy(ui->window);
    }
    g_free(target);
}

static void confirm(DocketUI *ui, int action, const char *target) {
    if (ui->confirming)
        return;
    ui->confirming = TRUE;
    ui->pending = action;
    ui->target = g_strdup(target);
    const char *question = action == DOCKET_CLOSE ? "Discard edits and close?"
                         : action == DOCKET_OPEN ? "Discard edits and open another Docket?"
                         : "Discard edits and reload the saved note?";
    GtkAlertDialog *dialog = gtk_alert_dialog_new("%s", question);
    const char *buttons[] = {"Cancel", "Discard", NULL};
    gtk_alert_dialog_set_buttons(dialog, buttons);
    gtk_alert_dialog_set_modal(dialog, TRUE);
    gtk_alert_dialog_set_cancel_button(dialog, 0);
    gtk_alert_dialog_set_default_button(dialog, 0);
    gtk_alert_dialog_choose(dialog, ui->window, NULL, response, ui);
    g_object_unref(dialog);
}

static gboolean close_requested(GtkWindow *window, DocketUI *ui) {
    (void)window;
    if (ui->confirming)
        return TRUE;
    if (!docketAction(ui->handle, ui, DOCKET_CLOSE, NULL, 0))
        return FALSE;
    confirm(ui, DOCKET_CLOSE, NULL);
    return TRUE;
}

static void save(GtkButton *button, DocketUI *ui) {
    (void)button;
    if (gtk_widget_get_sensitive(ui->save_button))
        docketAction(ui->handle, ui, DOCKET_SAVE, NULL, 0);
}

static void reload(GtkButton *button, DocketUI *ui) {
    (void)button;
    if (docketAction(ui->handle, ui, DOCKET_RELOAD, NULL, 0))
        confirm(ui, DOCKET_RELOAD, NULL);
}

static void open_target(DocketUI *ui, const char *target) {
    // Duplicate before the callback, which may replace the entry contents.
    char *id = g_strdup(target);
    if (docketAction(ui->handle, ui, DOCKET_OPEN, id, 0))
        confirm(ui, DOCKET_OPEN, id);
    g_free(id);
}

static void open_docket(GtkWidget *widget, DocketUI *ui) {
    (void)widget;
    open_target(ui, gtk_editable_get_text(GTK_EDITABLE(ui->id)));
}

static void open_row(GtkButton *button, DocketUI *ui) {
    open_target(ui, g_object_get_data(G_OBJECT(button), "docket-id"));
}

void docket_add_row(DocketUI *ui, const char *text, const char *id) {
    GtkWidget *label = gtk_label_new(text);
    gtk_label_set_wrap(GTK_LABEL(label), TRUE);
    gtk_label_set_wrap_mode(GTK_LABEL(label), PANGO_WRAP_WORD_CHAR);
    gtk_label_set_xalign(GTK_LABEL(label), 0);
    GtkWidget *row = label;
    if (*id) {
        row = gtk_button_new();
        gtk_button_set_child(GTK_BUTTON(row), label);
        g_object_set_data_full(G_OBJECT(row), "docket-id", g_strdup(id), g_free);
        g_signal_connect(row, "clicked", G_CALLBACK(open_row), ui);
    }
    gtk_box_append(ui->rows, row);
}

static void browse(GtkButton *button, DocketUI *ui) {
    (void)button;
    gtk_editable_set_text(GTK_EDITABLE(ui->query), "");
    docketAction(ui->handle, ui, DOCKET_BROWSE, NULL, 0);
}

static void search(GtkWidget *widget, DocketUI *ui) {
    (void)widget;
    docketAction(ui->handle, ui, DOCKET_SEARCH,
        (char *)gtk_editable_get_text(GTK_EDITABLE(ui->query)), 0);
}

static gboolean save_shortcut(GtkWidget *widget, GVariant *args, gpointer data) {
    (void)widget;
    (void)args;
    save(NULL, data);
    return TRUE;
}

static void activate(GtkApplication *app, DocketUI *ui) {
    GtkWindow *existing = gtk_application_get_active_window(app);
    if (existing) {
        gtk_window_present(existing);
        return;
    }
    ui->window = GTK_WINDOW(gtk_application_window_new(app));
    gtk_window_set_title(ui->window, "Docket");
    gtk_window_set_default_size(ui->window, 740, 560);
    g_signal_connect(ui->window, "close-request", G_CALLBACK(close_requested), ui);

    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
    gtk_widget_set_margin_top(box, 12);
    gtk_widget_set_margin_bottom(box, 12);
    gtk_widget_set_margin_start(box, 12);
    gtk_widget_set_margin_end(box, 12);
    gtk_window_set_child(ui->window, box);

    GtkWidget *navigation = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    gtk_box_append(GTK_BOX(box), navigation);
    GtkWidget *browse_button = gtk_button_new_with_mnemonic("_Browse Dockets");
    gtk_box_append(GTK_BOX(navigation), browse_button);
    ui->query = GTK_ENTRY(gtk_entry_new());
    gtk_entry_set_placeholder_text(ui->query, "Literal content search");
    gtk_accessible_update_property(GTK_ACCESSIBLE(ui->query),
        GTK_ACCESSIBLE_PROPERTY_LABEL, "Literal content search", -1);
    gtk_widget_set_hexpand(GTK_WIDGET(ui->query), TRUE);
    gtk_box_append(GTK_BOX(navigation), GTK_WIDGET(ui->query));
    GtkWidget *search_button = gtk_button_new_with_mnemonic("Searc_h");
    gtk_box_append(GTK_BOX(navigation), search_button);
    g_signal_connect(browse_button, "clicked", G_CALLBACK(browse), ui);
    g_signal_connect(ui->query, "activate", G_CALLBACK(search), ui);
    g_signal_connect(search_button, "clicked", G_CALLBACK(search), ui);

    ui->navigation_status = GTK_LABEL(gtk_label_new(NULL));
    gtk_label_set_xalign(ui->navigation_status, 0);
    gtk_label_set_wrap(ui->navigation_status, TRUE);
    gtk_box_append(GTK_BOX(box), GTK_WIDGET(ui->navigation_status));
    ui->rows = GTK_BOX(gtk_box_new(GTK_ORIENTATION_VERTICAL, 4));
    GtkWidget *results = gtk_scrolled_window_new();
    gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(results), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
    gtk_scrolled_window_set_min_content_height(GTK_SCROLLED_WINDOW(results), 120);
    gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(results), GTK_WIDGET(ui->rows));
    gtk_box_append(GTK_BOX(box), results);

    GtkWidget *toolbar = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    gtk_box_append(GTK_BOX(box), toolbar);
    GtkWidget *entry = gtk_entry_new();
    ui->id = GTK_ENTRY(entry);
    GtkWidget *label = gtk_label_new_with_mnemonic("Docket _ID");
    gtk_label_set_mnemonic_widget(GTK_LABEL(label), entry);
    gtk_box_append(GTK_BOX(toolbar), label);
    gtk_widget_set_hexpand(entry, TRUE);
    gtk_box_append(GTK_BOX(toolbar), entry);
    g_signal_connect(entry, "activate", G_CALLBACK(open_docket), ui);

    GtkWidget *open = gtk_button_new_with_mnemonic("_Open");
    GtkWidget *save_button = gtk_button_new_with_mnemonic("_Save");
    GtkWidget *reload_button = gtk_button_new_with_mnemonic("Discard / _Reload");
    ui->save_button = save_button;
    ui->reload_button = reload_button;
    gtk_widget_set_sensitive(save_button, FALSE);
    gtk_widget_set_sensitive(reload_button, FALSE);
    gtk_box_append(GTK_BOX(toolbar), open);
    gtk_box_append(GTK_BOX(toolbar), save_button);
    gtk_box_append(GTK_BOX(toolbar), reload_button);
    g_signal_connect(open, "clicked", G_CALLBACK(open_docket), ui);
    g_signal_connect(save_button, "clicked", G_CALLBACK(save), ui);
    g_signal_connect(reload_button, "clicked", G_CALLBACK(reload), ui);

    GtkWidget *view = gtk_text_view_new();
    ui->view = view;
    gtk_widget_set_sensitive(view, FALSE);
    gtk_text_view_set_wrap_mode(GTK_TEXT_VIEW(view), GTK_WRAP_WORD_CHAR);
    gtk_text_view_set_monospace(GTK_TEXT_VIEW(view), TRUE);
    gtk_text_view_set_accepts_tab(GTK_TEXT_VIEW(view), FALSE);
    gtk_accessible_update_property(GTK_ACCESSIBLE(view),
        GTK_ACCESSIBLE_PROPERTY_LABEL, "Docket note", -1);
    ui->buffer = gtk_text_view_get_buffer(GTK_TEXT_VIEW(view));
    g_signal_connect(ui->buffer, "changed", G_CALLBACK(changed), ui);
    GtkWidget *scroll = gtk_scrolled_window_new();
    gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), view);
    gtk_widget_set_vexpand(scroll, TRUE);
    gtk_box_append(GTK_BOX(box), scroll);

    ui->status = GTK_LABEL(gtk_label_new(NULL));
    gtk_label_set_xalign(ui->status, 0);
    gtk_label_set_wrap(ui->status, TRUE);
    gtk_label_set_selectable(ui->status, TRUE);
    gtk_box_append(GTK_BOX(box), GTK_WIDGET(ui->status));

    GtkShortcutController *keys = GTK_SHORTCUT_CONTROLLER(gtk_shortcut_controller_new());
    gtk_shortcut_controller_set_scope(keys, GTK_SHORTCUT_SCOPE_MANAGED);
    gtk_shortcut_controller_add_shortcut(keys, gtk_shortcut_new(
        gtk_keyval_trigger_new(GDK_KEY_s, GDK_CONTROL_MASK),
        gtk_callback_action_new(save_shortcut, ui, NULL)));
    gtk_widget_add_controller(GTK_WIDGET(ui->window), GTK_EVENT_CONTROLLER(keys));

    docketAction(ui->handle, ui, DOCKET_INIT, NULL, 0);
    gtk_window_set_focus(ui->window,
        gtk_widget_get_sensitive(view) ? view : GTK_WIDGET(ui->query));
    gtk_window_present(ui->window);
}

int docket_run(uintptr_t handle) {
    DocketUI ui = { .handle = handle };
    GtkApplication *app = gtk_application_new("io.github.docket.Editor", G_APPLICATION_NON_UNIQUE);
    g_signal_connect(app, "activate", G_CALLBACK(activate), &ui);
    int code = g_application_run(G_APPLICATION(app), 0, NULL);
    g_object_unref(app);
    g_free(ui.target);
    return code;
}
