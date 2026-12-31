/* Native GTK4 interaction probe. No WebView, workspace, or network access. */
#include <gtk/gtk.h>

static void check_text(GtkButton *button, gpointer data) {
    (void)button;
    GtkEntry *entry = g_object_get_data(G_OBJECT(data), "entry");
    GtkLabel *result = g_object_get_data(G_OBJECT(data), "result");
    const char *text = gtk_editable_get_text(GTK_EDITABLE(entry));
    if (g_strcmp0(text, "Docket GTK4 test") != 0) {
        gtk_label_set_text(result, "Enter the exact test text first.");
        return;
    }
    gtk_label_set_text(result, "Native GTK4 interaction passed.");
    g_print("native-gtk4-interaction-passed\n");
}

static void activate(GtkApplication *app) {
    GtkWidget *window = gtk_application_window_new(app);
    GtkWidget *box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 12);
    GtkWidget *instruction = gtk_label_new("Enter Docket GTK4 test, then select Check.");
    GtkWidget *entry = gtk_entry_new();
    GtkWidget *button = gtk_button_new_with_label("Check");
    GtkWidget *result = gtk_label_new("Waiting for input.");

    gtk_window_set_title(GTK_WINDOW(window), "Docket native GTK4 probe");
    gtk_window_set_default_size(GTK_WINDOW(window), 420, 220);
    gtk_widget_set_margin_top(box, 18);
    gtk_widget_set_margin_bottom(box, 18);
    gtk_widget_set_margin_start(box, 18);
    gtk_widget_set_margin_end(box, 18);
    gtk_box_append(GTK_BOX(box), instruction);
    gtk_box_append(GTK_BOX(box), entry);
    gtk_box_append(GTK_BOX(box), button);
    gtk_box_append(GTK_BOX(box), result);
    gtk_window_set_child(GTK_WINDOW(window), box);
    gtk_window_set_default_widget(GTK_WINDOW(window), button);
    gtk_entry_set_activates_default(GTK_ENTRY(entry), TRUE);
    g_object_set_data(G_OBJECT(window), "entry", entry);
    g_object_set_data(G_OBJECT(window), "result", result);
    g_signal_connect(button, "clicked", G_CALLBACK(check_text), window);
    gtk_window_present(GTK_WINDOW(window));
    gtk_widget_grab_focus(entry);
}

int main(int argc, char **argv) {
    GtkApplication *app = gtk_application_new("org.docket.GtkProbe", G_APPLICATION_NON_UNIQUE);
    g_signal_connect(app, "activate", G_CALLBACK(activate), NULL);
    int status = g_application_run(G_APPLICATION(app), argc, argv);
    g_object_unref(app);
    return status;
}
