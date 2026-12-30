/* Isolate WebKitGTK page loading from Wails. No workspace or network access. */
#include <gtk/gtk.h>
#include <webkit/webkit.h>

static gboolean loaded = FALSE;
static gboolean failed = FALSE;

static void on_load(WebKitWebView *view, WebKitLoadEvent event, gpointer data) {
    (void)view;
    (void)data;
    switch (event) {
    case WEBKIT_LOAD_STARTED:
        g_print("native-webkit-load-started\n");
        break;
    case WEBKIT_LOAD_REDIRECTED:
        g_print("native-webkit-load-redirected\n");
        break;
    case WEBKIT_LOAD_COMMITTED:
        g_print("native-webkit-load-committed\n");
        break;
    case WEBKIT_LOAD_FINISHED:
        if (failed) break;
        loaded = TRUE;
        g_print("native-webkit-load-finished\n");
        break;
    }
}

static gboolean on_failure(WebKitWebView *view, WebKitLoadEvent event,
                           const char *uri, GError *error, gpointer data) {
    (void)view;
    (void)uri;
    failed = TRUE;
    g_printerr("native-webkit-load-failed: stage=%d error=%s\n", event, error->message);
    g_application_quit(data);
    return TRUE;
}

static void on_termination(WebKitWebView *view, WebKitWebProcessTerminationReason reason,
                           gpointer data) {
    (void)view;
    failed = TRUE;
    g_printerr("native-webkit-process-terminated: reason=%d\n", reason);
    g_application_quit(data);
}

static gboolean deadline(gpointer app) {
    g_application_quit(app);
    return G_SOURCE_REMOVE;
}

static void activate(GtkApplication *app) {
    GtkWidget *window = gtk_application_window_new(app);
    GtkWidget *view = webkit_web_view_new();
    g_signal_connect(view, "load-changed", G_CALLBACK(on_load), NULL);
    g_signal_connect(view, "load-failed", G_CALLBACK(on_failure), app);
    g_signal_connect(view, "web-process-terminated", G_CALLBACK(on_termination), app);
    g_print("native-webkit-display: %s\n", G_OBJECT_TYPE_NAME(gtk_widget_get_display(window)));
    gtk_window_set_title(GTK_WINDOW(window), "Docket native WebKit probe");
    gtk_window_set_default_size(GTK_WINDOW(window), 480, 300);
    gtk_window_set_child(GTK_WINDOW(window), view);
    gtk_window_present(GTK_WINDOW(window));
    webkit_web_view_load_html(WEBKIT_WEB_VIEW(view), "<h1>Native WebKit loaded</h1>", NULL);
    g_timeout_add_seconds(8, deadline, app);
}

int main(int argc, char **argv) {
    GtkApplication *app = gtk_application_new("org.docket.WebKitProbe", G_APPLICATION_NON_UNIQUE);
    g_signal_connect(app, "activate", G_CALLBACK(activate), NULL);
    int status = g_application_run(G_APPLICATION(app), argc, argv);
    g_object_unref(app);
    if (status != 0) return status;
    if (!loaded || failed) {
        g_printerr("Native WebKit did not report a completed load\n");
        return 1;
    }
    return 0;
}
