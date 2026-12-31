//go:build linux && cgo && gtk4

#include <gtk/gtk.h>
#include <stdint.h>
#include <stdlib.h>
#include "_cgo_export.h"

typedef struct {
    uintptr_t handle;
    GtkTextBuffer *buffer;
    GtkLabel *status;
    GtkWidget *save;
    GtkTextView *text;
    GtkDropDown *projects;
    GtkDropDown *dockets;
    GtkSearchEntry *query;
    GtkLabel *choices_label;
} Editor;

static void load(GtkButton *button, gpointer data) {
    (void)button;
    Editor *editor = data;
    if (gtk_text_buffer_get_modified(editor->buffer)) {
        gtk_label_set_text(editor->status, "Unsaved draft kept. Use Discard and reload to replace it.");
        return;
    }
    char *body = NULL;
    char *status = loadNote(editor->handle, &body);
    if (body) {
        gtk_text_buffer_set_text(editor->buffer, body, -1);
        gtk_text_buffer_set_modified(editor->buffer, FALSE);
        gtk_widget_set_sensitive(editor->save, TRUE);
        gtk_text_view_set_editable(editor->text, TRUE);
        free(body);
    }
    gtk_label_set_text(editor->status, status);
    free(status);
}

static void discard(GtkButton *button, gpointer data) {
    Editor *editor = data;
    gboolean modified = gtk_text_buffer_get_modified(editor->buffer);
    gtk_text_buffer_set_modified(editor->buffer, FALSE);
    load(button, data);
    /* A successful load resets the buffer, but on error keep the dirty flag. */
    if (modified && !g_str_has_prefix(gtk_label_get_text(editor->status), "Loaded revision "))
        gtk_text_buffer_set_modified(editor->buffer, TRUE);
}

static void save(GtkButton *button, gpointer data) {
    (void)button;
    Editor *editor = data;
    GtkTextIter start, end;
    gtk_text_buffer_get_bounds(editor->buffer, &start, &end);
    char *body = gtk_text_buffer_get_text(editor->buffer, &start, &end, FALSE);
    int saved = 0;
    char *status = saveNote(editor->handle, body, &saved);
    if (saved) gtk_text_buffer_set_modified(editor->buffer, FALSE);
    gtk_label_set_text(editor->status, status);
    g_free(body);
    free(status);
}

static gboolean close_editor(GtkWindow *window, gpointer data) {
    (void)window;
    Editor *editor = data;
    if (!gtk_text_buffer_get_modified(editor->buffer)) return FALSE;
    gtk_label_set_text(editor->status, "Unsaved draft kept. Save or discard before closing.");
    return TRUE;
}

static void set_choices(GtkDropDown *dropdown, const char *labels) {
    char **items = g_strsplit(labels ? labels : "", "\n", -1);
    GtkStringList *model = gtk_string_list_new((const char *const *)items);
    gtk_drop_down_set_model(dropdown, G_LIST_MODEL(model));
    g_object_unref(model);
    g_strfreev(items);
}

static void project_changed(GObject *object, GParamSpec *param, gpointer data) {
    (void)object;
    (void)param;
    Editor *editor = data;
    guint index = gtk_drop_down_get_selected(editor->projects);
    char *items = NULL;
    char *error = index == GTK_INVALID_LIST_POSITION ? NULL : listDockets(editor->handle, index, &items);
    set_choices(editor->dockets, items);
    gtk_label_set_text(editor->choices_label, "Dockets in selected project");
    if (error) gtk_label_set_text(editor->status, error);
    free(items);
    free(error);
}

static void search(GtkSearchEntry *entry, gpointer data) {
    Editor *editor = data;
    const char *query = gtk_editable_get_text(GTK_EDITABLE(entry));
    if (!*query) {
        project_changed(NULL, NULL, editor);
        return;
    }
    char *items = NULL;
    char *error = searchDockets(editor->handle, (char *)query, &items);
    if (error) {
        gtk_label_set_text(editor->status, error);
    } else {
        set_choices(editor->dockets, items);
        gtk_label_set_text(editor->choices_label, *items ? "Workspace search results" : "No matching Dockets");
    }
    free(items);
    free(error);
}

static void open_docket(GtkButton *button, gpointer data) {
    Editor *editor = data;
    if (gtk_text_buffer_get_modified(editor->buffer)) {
        gtk_label_set_text(editor->status, "Unsaved draft kept. Save or discard before opening another Docket.");
        return;
    }
    char *error = selectDocket(editor->handle, gtk_drop_down_get_selected(editor->dockets));
    if (error) {
        gtk_label_set_text(editor->status, error);
        free(error);
        return;
    }
    gtk_widget_set_sensitive(editor->save, FALSE);
    gtk_text_view_set_editable(editor->text, FALSE);
    gtk_text_buffer_set_text(editor->buffer, "", -1);
    gtk_text_buffer_set_modified(editor->buffer, FALSE);
    load(button, editor);
}

static void activate(GtkApplication *app, gpointer data) {
    Editor *editor = data;
    GtkWidget *window = gtk_application_window_new(app);
    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *scroll = gtk_scrolled_window_new();
    GtkWidget *text = gtk_text_view_new();
    GtkWidget *open = gtk_button_new_with_label("Open selected Docket");
    GtkWidget *buttons = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
    GtkWidget *reload = gtk_button_new_with_label("Reload");
    GtkWidget *reset = gtk_button_new_with_label("Discard and reload");
    editor->save = gtk_button_new_with_label("Save");
    editor->status = GTK_LABEL(gtk_label_new(NULL));
    editor->buffer = gtk_text_view_get_buffer(GTK_TEXT_VIEW(text));
    editor->text = GTK_TEXT_VIEW(text);
    gtk_text_view_set_editable(editor->text, FALSE);
    editor->projects = GTK_DROP_DOWN(gtk_drop_down_new(NULL, NULL));
    editor->dockets = GTK_DROP_DOWN(gtk_drop_down_new(NULL, NULL));
    editor->query = GTK_SEARCH_ENTRY(gtk_search_entry_new());
    editor->choices_label = GTK_LABEL(gtk_label_new(NULL));
    gtk_window_set_title(GTK_WINDOW(window), "Docket GTK4 note prototype");
    gtk_window_set_default_size(GTK_WINDOW(window), 620, 380);
    gtk_widget_set_margin_start(box, 12);
    gtk_widget_set_margin_end(box, 12);
    gtk_widget_set_margin_top(box, 12);
    gtk_widget_set_margin_bottom(box, 12);
    gtk_widget_set_vexpand(scroll, TRUE);
    gtk_text_view_set_wrap_mode(GTK_TEXT_VIEW(text), GTK_WRAP_WORD_CHAR);
    gtk_label_set_wrap(editor->status, TRUE);
    gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), text);
    gtk_box_append(GTK_BOX(box), gtk_label_new("Project"));
    gtk_box_append(GTK_BOX(box), GTK_WIDGET(editor->projects));
    gtk_box_append(GTK_BOX(box), gtk_label_new("Search workspace (Enter; clear and Enter to reset)"));
    gtk_box_append(GTK_BOX(box), GTK_WIDGET(editor->query));
    gtk_box_append(GTK_BOX(box), GTK_WIDGET(editor->choices_label));
    gtk_box_append(GTK_BOX(box), GTK_WIDGET(editor->dockets));
    gtk_box_append(GTK_BOX(box), open);
    gtk_box_append(GTK_BOX(box), gtk_label_new("Docket note (plain text)"));
    gtk_box_append(GTK_BOX(box), scroll);
    gtk_box_append(GTK_BOX(buttons), editor->save);
    gtk_box_append(GTK_BOX(buttons), reload);
    gtk_box_append(GTK_BOX(buttons), reset);
    gtk_box_append(GTK_BOX(box), buttons);
    gtk_box_append(GTK_BOX(box), GTK_WIDGET(editor->status));
    gtk_window_set_child(GTK_WINDOW(window), box);
    gtk_widget_set_sensitive(editor->save, FALSE);
    g_signal_connect(editor->save, "clicked", G_CALLBACK(save), editor);
    g_signal_connect(reload, "clicked", G_CALLBACK(load), editor);
    g_signal_connect(reset, "clicked", G_CALLBACK(discard), editor);
    g_signal_connect(window, "close-request", G_CALLBACK(close_editor), editor);
    g_signal_connect(open, "clicked", G_CALLBACK(open_docket), editor);
    g_signal_connect(editor->query, "activate", G_CALLBACK(search), editor);
    char *items = NULL;
    char *error = listProjects(editor->handle, &items);
    set_choices(editor->projects, items);
    free(items);
    g_signal_connect(editor->projects, "notify::selected", G_CALLBACK(project_changed), editor);
    load(NULL, editor);
    project_changed(NULL, NULL, editor);
    if (error) {
        gtk_label_set_text(editor->status, error);
        free(error);
    }
    gtk_window_present(GTK_WINDOW(window));
    gtk_widget_grab_focus(text);
}

int run_editor(uintptr_t handle) {
    Editor editor = {.handle = handle};
    GtkApplication *app = gtk_application_new("org.docket.NativeEditor", G_APPLICATION_NON_UNIQUE);
    g_signal_connect(app, "activate", G_CALLBACK(activate), &editor);
    int status = g_application_run(G_APPLICATION(app), 0, NULL);
    g_object_unref(app);
    return status;
}
